package api

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestScheduleCRUD(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "api-schedules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	s, err := database.CreateSession("排程", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	shell, err := database.CreateSession("shell", "", "", "default", "claude", nil, "shell")
	if err != nil {
		t.Fatal(err)
	}
	telegram, err := database.CreateSession("tg", "", "", "default", "telegram", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	questions, err := database.CreateSession("問答", "", "", "default", "codex", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE sessions SET codex_mode = ? WHERE id = ?`, db.CodexModeQuestions, questions.ID); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	h := NewSchedulesHandler(database)
	app.Get("/schedules", h.List)
	app.Post("/schedules", h.Create)
	app.Patch("/schedules/:id", h.Patch)
	app.Delete("/schedules/:id", h.Delete)

	ok := `{"session_id":"` + s.ID + `","prompt":"看 PR","kind":"daily","time_of_day":"09:00"}`
	for name, body := range map[string]string{
		"間隔太短":       `{"session_id":"` + s.ID + `","prompt":"x","kind":"interval","interval_minutes":14}`,
		"單次已過":       `{"session_id":"` + s.ID + `","prompt":"x","kind":"once","run_at":"2020-01-01T09:00"}`,
		"空白指令":       strings.Replace(ok, "看 PR", "  ", 1),
		"會話不存在":      strings.Replace(ok, s.ID, "nope", 1),
		"shell 模式":   strings.Replace(ok, s.ID, shell.ID, 1),
		"telegram 型": strings.Replace(ok, s.ID, telegram.ID, 1),
		"codex 問答":   strings.Replace(ok, s.ID, questions.ID, 1),
	} {
		if code, res := doCategory(t, app, "POST", "/schedules", body); code != 400 {
			t.Errorf("%s: %d %s", name, code, res)
		}
	}
	code, res := doCategory(t, app, "POST", "/schedules", ok)
	var made db.Schedule
	if code != 201 || json.Unmarshal(res, &made) != nil || !made.Enabled || made.NextRunAt == "" {
		t.Fatalf("create %d %s", code, res)
	}
	path := "/schedules/" + strconv.FormatInt(made.ID, 10)

	// 停用後再啟用：失敗次數歸零並重算下次時間。
	if _, err := database.Exec(`UPDATE schedules SET fail_count = 3, enabled = 0, next_run_at = '' WHERE id = ?`, made.ID); err != nil {
		t.Fatal(err)
	}
	code, res = doCategory(t, app, "PATCH", path, `{"enabled":true}`)
	var got db.Schedule
	if code != 200 || json.Unmarshal(res, &got) != nil || !got.Enabled || got.FailCount != 0 || got.NextRunAt == "" || got.Prompt != "看 PR" {
		t.Fatalf("enable %d %s", code, res)
	}
	if code, res = doCategory(t, app, "PATCH", path, `{"kind":"interval","interval_minutes":1}`); code != 400 {
		t.Fatalf("改成太短要拒絕 %d %s", code, res)
	}
	if code, res = doCategory(t, app, "GET", "/schedules", ""); code != 200 || !strings.Contains(string(res), "看 PR") {
		t.Fatalf("list %d %s", code, res)
	}
	if code, _ = doCategory(t, app, "DELETE", path, ""); code != 204 {
		t.Fatalf("delete %d", code)
	}
	if code, _ = doCategory(t, app, "DELETE", path, ""); code != 404 {
		t.Fatalf("delete again %d", code)
	}
}

// 畫面每次儲存都會送出時間欄位：值沒變就不可重算下次時間或歸零失敗次數。
func TestScheduleEditPromptKeepsTiming(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "api-schedules-edit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	s, err := database.CreateSession("排程", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	h := NewSchedulesHandler(database)
	app.Patch("/schedules/:id", h.Patch)
	made, err := database.CreateSchedule(db.Schedule{SessionID: s.ID, Prompt: "舊", Kind: "interval", IntervalMinutes: 1440,
		Enabled: true, NextRunAt: "2026-12-26T01:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	done, err := database.CreateSchedule(db.Schedule{SessionID: s.ID, Prompt: "舊", Kind: "once", RunAt: "2020-01-01T00:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE schedules SET fail_count = 2 WHERE id = ?`, made.ID); err != nil {
		t.Fatal(err)
	}
	patch := func(id int64, body string) db.Schedule {
		t.Helper()
		code, res := doCategory(t, app, "PATCH", "/schedules/"+strconv.FormatInt(id, 10), body)
		var got db.Schedule
		if code != 200 || json.Unmarshal(res, &got) != nil {
			t.Fatalf("%d %s", code, res)
		}
		return got
	}
	got := patch(made.ID, `{"prompt":"新","kind":"interval","interval_minutes":1440}`)
	if got.Prompt != "新" || got.NextRunAt != "2026-12-26T01:00:00Z" || got.FailCount != 2 {
		t.Fatalf("只改指令：%+v", got)
	}
	if got = patch(done.ID, `{"prompt":"新","kind":"once"}`); got.Prompt != "新" || got.Enabled {
		t.Fatalf("跑完的單次排程要能改指令：%+v", got)
	}
	if got = patch(made.ID, `{"interval_minutes":60}`); got.NextRunAt == "2026-12-26T01:00:00Z" || got.FailCount != 0 {
		t.Fatalf("時間改了要重算：%+v", got)
	}
}
