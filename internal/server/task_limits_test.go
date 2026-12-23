package server

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func TestApplyStoredTaskLimitsPrefersSavedThenConfig(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/stored_limits.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	t.Cleanup(func() { ws.SetTaskLimits(taskrules.Limits{Global: 3, PerAgent: 2}) })

	cfg := &config.Config{QuotaGuardPercent: 90}
	cfg.Tasks.GlobalLimit = 4
	cfg.Tasks.PerAgentLimit = 3
	applyStoredTaskLimits(database, cfg)

	if _, err := database.PutGeneralSettings([]byte(`{"quotaGuardPercent":90,"taskGlobalLimit":5,"taskPerAgentLimit":5}`)); err != nil {
		t.Fatal(err)
	}
	applyStoredTaskLimits(database, cfg)

	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 5)
	for i := 0; i < 5; i++ {
		session, err := database.CreateSession("claude", "", t.TempDir(), "default", "claude", nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		task, err := database.CreateTask(db.Task{
			RoomID: room.ID, SessionID: session.ID, Title: "t", Goal: "做",
			AgentType: "claude", WorkDir: session.WorkDir, Phase: taskrules.PhaseQueued,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
	}
	if _, err := ws.ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	active := 0
	for _, id := range ids {
		task, err := database.GetTask(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.Phase == taskrules.PhaseActive {
			active++
		}
	}
	if active != 5 {
		t.Fatalf("重開後應沿用畫面存過的 5，got %d", active)
	}
}
