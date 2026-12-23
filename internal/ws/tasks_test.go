package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

func TestNoteTaskSessionIdleSavesResult(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/idle.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := database.CreateSession("claude 1", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	task, err := database.CreateTask(db.Task{
		RoomID: room.ID, SessionID: session.ID, Title: "做完", Goal: "做完", AgentType: "claude",
		WorkDir: session.WorkDir, Phase: taskrules.PhaseActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePendingMessage(session.ID); err != nil {
		t.Fatal(err)
	}
	// 直接寫一則已完成的助手回覆。
	if _, err := database.Exec(`INSERT INTO messages (session_id, role, content, status) VALUES (?, 'claude', '結論在此', 'done')`, session.ID); err != nil {
		t.Fatal(err)
	}
	noteTaskSessionIdle(database, session.ID, "")
	got, err := database.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ResultText != "結論在此" {
		t.Fatalf("result_text = %q", got.ResultText)
	}
	if taskrules.ScreenState(got.Phase, db.SessionStatusIdle, got.ResultText != "") != taskrules.StateResult {
		t.Fatal("有結論且閒置應為 result")
	}
}

func TestRecoverInterruptedTasksRequeuesPrompt(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/recover.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := database.CreateSession("claude 1", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	task, err := database.CreateTask(db.Task{
		RoomID: room.ID, SessionID: session.ID, Title: "中斷", Goal: "繼續做", UserText: "繼續做",
		AgentType: "claude", WorkDir: session.WorkDir, Phase: taskrules.PhaseActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	wake, err := RecoverInterruptedTasks(database)
	if err != nil {
		t.Fatal(err)
	}
	if len(wake) != 1 || wake[0] != session.ID {
		t.Fatalf("應喚醒中斷任務，wake=%v", wake)
	}
	n, err := database.CountQueuedMessages(session.ID)
	if err != nil || n != 1 {
		t.Fatalf("應排入恢復訊息 n=%d err=%v", n, err)
	}
}
