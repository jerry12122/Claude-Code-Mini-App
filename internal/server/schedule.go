package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/schedrules"
)

const scheduleEvery = 30 * time.Second

// scheduleOutcome 是一次送出的結果：started，或跳過原因。失敗另外以 error 回傳。
type scheduleOutcome struct {
	started bool
	reason  string
}

type scheduleRunner func(context.Context, db.Schedule) (scheduleOutcome, error)

func (r roomRuntime) watchSchedules(ctx context.Context) {
	// 上次行程留下、還沒結算的執行：結果無從得知，不算成功也不算失敗。
	if err := r.db.AbandonPendingSchedules(); err != nil {
		slog.Error("[schedule] abandon", "err", err)
	}
	ticker := time.NewTicker(scheduleEvery)
	defer ticker.Stop()
	for {
		r.runSchedules(ctx, time.Now(), r.wakeSchedule)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runSchedules 先結算上一輪送出的，再送這一輪到期的。
func (r roomRuntime) runSchedules(ctx context.Context, now time.Time, run scheduleRunner) {
	r.settleSchedules()
	due, err := r.db.ClaimDueSchedules(now, func(s db.Schedule) (time.Time, bool) {
		return schedrules.Next(api.ScheduleRule(s), now.In(time.Local))
	})
	if err != nil {
		slog.Error("[schedule] claim", "err", err)
		return
	}
	for _, s := range due {
		if ctx.Err() != nil {
			return
		}
		if err := r.runSchedule(ctx, now, s, run); err != nil {
			slog.Error("[schedule] record", "schedule", s.ID, "err", err)
		}
	}
}

func (r roomRuntime) runSchedule(ctx context.Context, now time.Time, s db.Schedule, run scheduleRunner) error {
	if s.PendingSince != "" {
		return r.db.SkipScheduleRun(s.ID, now, "上一次還沒跑完")
	}
	out, runErr := run(ctx, s)
	if runErr == nil && !out.started {
		return r.db.SkipScheduleRun(s.ID, now, out.reason)
	}
	if err := r.db.StartScheduleRun(s.ID, now); err != nil {
		return err
	}
	if runErr != nil {
		slog.Warn("[schedule] run", "schedule", s.ID, "err", runErr)
		return r.db.FinishScheduleRun(s.ID, runErr.Error())
	}
	return nil
}

// settleSchedules 把已回到閒置的執行結算掉：送出之後記到的錯誤算這一次的。
func (r roomRuntime) settleSchedules() {
	pending, err := r.db.PendingSchedules()
	if err != nil {
		slog.Error("[schedule] pending", "err", err)
		return
	}
	for _, s := range pending {
		sess, err := r.db.GetSession(s.SessionID)
		if err != nil {
			slog.Error("[schedule] session", "schedule", s.ID, "err", err)
			continue
		}
		queued, err := r.db.CountQueuedMessages(s.SessionID)
		if err != nil || queued > 0 || sess.Status != db.SessionStatusIdle {
			continue
		}
		errText := ""
		since, sinceErr := time.Parse(time.RFC3339, s.PendingSince)
		failed, failedErr := time.Parse(time.DateTime, sess.LastErrorAt)
		if sinceErr == nil && failedErr == nil && !failed.Before(since) {
			errText = sess.LastErrorText
		}
		if err := r.db.FinishScheduleRun(s.ID, errText); err != nil {
			slog.Error("[schedule] finish", "schedule", s.ID, "err", err)
		}
	}
}

func (r roomRuntime) wakeSchedule(ctx context.Context, s db.Schedule) (scheduleOutcome, error) {
	payload, err := r.wakeSession(ctx, s.SessionID, 10*time.Second,
		map[string]any{"type": "schedule_run", "data": s.Prompt, "fresh_context": s.FreshContext}, "schedule_ran")
	if err != nil {
		return scheduleOutcome{}, err
	}
	var ack struct {
		Started *bool  `json:"started"`
		Code    string `json:"code"`
		Content string `json:"content"`
	}
	if json.Unmarshal(payload, &ack) != nil || ack.Started == nil {
		return scheduleOutcome{}, errors.New("schedule_ran 缺少 started")
	}
	if ack.Code == "failed" {
		return scheduleOutcome{}, errors.New(ack.Content)
	}
	return scheduleOutcome{started: *ack.Started, reason: ack.Content}, nil
}
