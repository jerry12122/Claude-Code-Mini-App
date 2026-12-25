package api

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/schedrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// localMinute 是 <input type="datetime-local"> 的格式；依伺服器時區解讀。
const localMinute = "2006-01-02T15:04"

// ScheduleRule 把儲存的排程轉成時間規則；API 與伺服器迴圈共用。
func ScheduleRule(s db.Schedule) schedrules.Rule {
	runAt, _ := time.Parse(time.RFC3339, s.RunAt)
	return schedrules.Rule{Kind: s.Kind, RunAt: runAt, TimeOfDay: s.TimeOfDay, Weekdays: s.Weekdays, IntervalMinutes: s.IntervalMinutes}
}

type SchedulesHandler struct{ db *db.DB }

func NewSchedulesHandler(database *db.DB) *SchedulesHandler { return &SchedulesHandler{db: database} }

type scheduleBody struct {
	SessionID       *string `json:"session_id"`
	Prompt          *string `json:"prompt"`
	Kind            *string `json:"kind"`
	RunAt           *string `json:"run_at"`
	TimeOfDay       *string `json:"time_of_day"`
	Weekdays        *[]int  `json:"weekdays"`
	IntervalMinutes *int    `json:"interval_minutes"`
	FreshContext    *bool   `json:"fresh_context"`
	Enabled         *bool   `json:"enabled"`
}

func set[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

// apply 把請求併進 s，必要時驗證並重算下次時間；回傳給使用者看的錯誤。
func (h *SchedulesHandler) apply(s *db.Schedule, b scheduleBody, creating bool) error {
	wasEnabled := s.Enabled
	set(&s.SessionID, b.SessionID)
	set(&s.Prompt, b.Prompt)
	set(&s.Kind, b.Kind)
	set(&s.TimeOfDay, b.TimeOfDay)
	set(&s.Weekdays, b.Weekdays)
	set(&s.IntervalMinutes, b.IntervalMinutes)
	set(&s.FreshContext, b.FreshContext)
	set(&s.Enabled, b.Enabled)
	if b.RunAt != nil {
		at, err := time.Parse(time.RFC3339, *b.RunAt)
		if err != nil {
			at, err = time.ParseInLocation(localMinute, *b.RunAt, time.Local)
		}
		if err != nil {
			return errors.New("單次時間格式不正確")
		}
		s.RunAt = db.ScheduleTime(at)
	}
	ruleChanged := b.Kind != nil || b.RunAt != nil || b.TimeOfDay != nil || b.Weekdays != nil || b.IntervalMinutes != nil
	reenabled := s.Enabled && !wasEnabled
	// 只是停用或改指令時不重驗時間：已過期的單次排程也要能停用。
	if !creating && !ruleChanged && !reenabled && b.Prompt == nil && b.SessionID == nil {
		if !s.Enabled {
			s.NextRunAt = ""
		}
		return nil
	}
	if s.Prompt = strings.TrimSpace(s.Prompt); s.Prompt == "" {
		return errors.New("指令不可空白")
	}
	sess, err := h.db.GetSession(s.SessionID)
	if err != nil {
		return errors.New("會話不存在")
	}
	if reason := ws.ScheduleUnsupported(sess); reason != "" {
		return errors.New(reason)
	}
	if !creating && !ruleChanged && !reenabled {
		if !s.Enabled {
			s.NextRunAt = ""
		}
		return nil
	}
	now := time.Now()
	if err := schedrules.Validate(ScheduleRule(*s), now); err != nil {
		return err
	}
	s.NextRunAt, s.FailCount = "", 0
	if next, ok := schedrules.Next(ScheduleRule(*s), now); ok && s.Enabled {
		s.NextRunAt = db.ScheduleTime(next)
	}
	return nil
}

func (h *SchedulesHandler) List(c *fiber.Ctx) error {
	list, err := h.db.ListSchedules()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(list)
}

func (h *SchedulesHandler) Create(c *fiber.Ctx) error {
	var body scheduleBody
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	s := db.Schedule{Enabled: true, Weekdays: []int{}}
	if err := h.apply(&s, body, true); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	made, err := h.db.CreateSchedule(s)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(201).JSON(made)
}

func (h *SchedulesHandler) load(c *fiber.Ctx) (*db.Schedule, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return nil, sql.ErrNoRows
	}
	return h.db.GetSchedule(id)
}

func (h *SchedulesHandler) Patch(c *fiber.Ctx) error {
	s, err := h.load(c)
	if err != nil {
		return scheduleError(c, err)
	}
	var body scheduleBody
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.apply(s, body, false); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.db.UpdateSchedule(*s); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(s)
}

func (h *SchedulesHandler) Delete(c *fiber.Ctx) error {
	s, err := h.load(c)
	if err == nil {
		err = h.db.DeleteSchedule(s.ID)
	}
	if err != nil {
		return scheduleError(c, err)
	}
	return c.SendStatus(204)
}

func scheduleError(c *fiber.Ctx, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return c.Status(404).JSON(fiber.Map{"error": "排程不存在"})
	}
	return c.Status(500).JSON(fiber.Map{"error": err.Error()})
}
