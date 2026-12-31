package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

func TestFinishRoomTasksOnlyClosesReported(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/finish.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("主題空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := database.CreateRoom("別的空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	add := func(roomID, title, phase, result, status string) string {
		t.Helper()
		s, err := database.CreateSession(title, "", t.TempDir(), "default", "claude", nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		if err := database.UpdateSessionStatus(s.ID, status); err != nil {
			t.Fatal(err)
		}
		task, err := database.CreateTask(db.Task{RoomID: roomID, SessionID: s.ID, Title: title, AgentType: "claude", WorkDir: s.WorkDir, Phase: phase, ResultText: result})
		if err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	reported := add(room.ID, "已回報", taskrules.PhaseActive, "結論", db.SessionStatusIdle)
	keep := map[string]string{
		add(room.ID, "又在跑", taskrules.PhaseActive, "舊結論", db.SessionStatusRunning):         taskrules.PhaseActive,
		add(room.ID, "等授權", taskrules.PhaseActive, "舊結論", db.SessionStatusAwaitingConfirm): taskrules.PhaseActive,
		add(room.ID, "排隊", taskrules.PhaseQueued, "", db.SessionStatusIdle):                taskrules.PhaseQueued,
		add(other.ID, "別的空間", taskrules.PhaseActive, "結論", db.SessionStatusIdle):           taskrules.PhaseActive,
	}
	ids := []string{reported, "沒有這個"}
	for id := range keep {
		ids = append(ids, id)
	}
	finished, skipped := FinishRoomTasks(database, room.ID, ids)
	if len(finished) != 1 || finished[0] != reported || len(skipped) != len(keep)+1 {
		t.Fatalf("finished=%v skipped=%+v", finished, skipped)
	}
	keep[reported] = taskrules.PhaseDone
	for id, want := range keep {
		if task, err := database.GetTask(id); err != nil || task.Phase != want {
			t.Fatalf("%+v %v，應為 %s", task, err, want)
		}
	}
}
