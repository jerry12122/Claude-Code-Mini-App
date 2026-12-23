package server

import (
	"context"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func taskLimitsFromConfig(cfg *config.Config) taskrules.Limits {
	limits := taskrules.Limits{Global: 3, PerAgent: 2}
	if cfg == nil {
		return limits
	}
	if cfg.Tasks.GlobalLimit > 0 {
		limits.Global = cfg.Tasks.GlobalLimit
	}
	if cfg.Tasks.PerAgentLimit > 0 {
		limits.PerAgent = cfg.Tasks.PerAgentLimit
	}
	return limits
}

// applyStoredTaskLimits 啟動時依「畫面存過 → config.yaml → 預設」套上任務上限。
func applyStoredTaskLimits(database *db.DB, cfg *config.Config) {
	limits := taskLimitsFromConfig(cfg)
	if database != nil {
		guard := 90.0
		if cfg != nil {
			guard = cfg.QuotaGuardPercent
		}
		if eff, err := database.EffectiveGeneralSettingsWithTasks(guard, limits.Global, limits.PerAgent); err == nil {
			limits = taskrules.Limits{Global: eff.TaskGlobalLimit, PerAgent: eff.TaskPerAgentLimit}
		}
	}
	ws.SetTaskLimits(limits)
}

func (r roomRuntime) registerTaskRoutes(app *fiber.App, auth fiber.Handler) {
	h := api.NewTasksHandler(r.db)
	h.Kick = r.kickTasks
	h.OnSharesRevoked = func(ids []int64) {
		for _, id := range ids {
			ws.KickShare(id)
		}
	}
	app.Get("/rooms/:id/tasks", auth, h.List)
	app.Post("/rooms/:id/tasks", auth, h.Create)
	app.Get("/tasks/:id", auth, h.Get)
	app.Post("/tasks/:id/cancel", auth, h.Cancel)
	app.Post("/tasks/:id/done", auth, h.Done)
	app.Post("/tasks/:id/reopen", auth, h.Reopen)
	app.Delete("/tasks/:id", auth, h.Delete)
}

func (r roomRuntime) kickTasks() {
	wake, err := ws.ScheduleTasks(r.db)
	if err != nil {
		slog.Error("[task] schedule", "err", err)
	}
	r.wakeTaskSessions(context.Background(), wake)
	more, err := ws.TaskSessionsToWake(r.db)
	if err != nil {
		slog.Error("[task] wake list", "err", err)
		return
	}
	r.wakeTaskSessions(context.Background(), more)
	r.wakeTaskSessions(context.Background(), ws.FlushDueTaskReports(r.db, time.Now()))
	managers, err := r.db.TaskManagersToWake()
	if err != nil {
		slog.Error("[task] manager wake list", "err", err)
		return
	}
	r.wakeTaskSessions(context.Background(), managers)
}

func (r roomRuntime) wakeTaskSessions(ctx context.Context, ids []string) {
	seen := map[string]struct{}{}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if err := r.wake(ctx, id); err != nil {
			slog.Warn("[task] wake will retry", "session", id, "err", err)
		}
	}
}

func (r roomRuntime) recoverTasks(ctx context.Context) {
	if err := ws.EnsureAllTaskRoomManagers(r.db); err != nil {
		slog.Error("[task] manager", "err", err)
	}
	if err := ws.RecoverUnconfirmedTaskReports(r.db); err != nil {
		slog.Error("[task] recover reports", "err", err)
	}
	wake, err := ws.RecoverInterruptedTasks(r.db)
	if err != nil {
		slog.Error("[task] recover", "err", err)
	}
	r.wakeTaskSessions(ctx, wake)
	r.kickTasks()
}

func (r roomRuntime) watchTasks(ctx context.Context) {
	r.recoverTasks(ctx)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.kickTasks()
		}
	}
}
