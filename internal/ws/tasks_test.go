package ws

import (
	"fmt"
	"strings"
	"sync"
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

func TestScheduleTasksIncludesParentConclusion(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/inherit.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	parentSession, err := database.CreateSession("claude 1", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(parentSession.ID, "user", "父任務裡不該被複製的對話", ""); err != nil {
		t.Fatal(err)
	}
	parent, err := database.CreateTask(db.Task{
		RoomID: room.ID, SessionID: parentSession.ID, Title: "先查", Goal: "先查", AgentType: "claude",
		WorkDir: parentSession.WorkDir, Phase: taskrules.PhaseDone, ResultText: "結論是權杖過期",
	})
	if err != nil {
		t.Fatal(err)
	}
	childSession, err := database.CreateSession("claude 2", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	child, err := database.CreateTask(db.Task{
		RoomID: room.ID, ParentID: parent.ID, SessionID: childSession.ID, Title: "接著修", Goal: "修好登入",
		UserText: "修好登入", AgentType: "claude", WorkDir: childSession.WorkDir, Phase: taskrules.PhaseQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(childSession.ID, child.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	queued, err := database.ListQueuedMessages(childSession.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 {
		t.Fatalf("子任務應有第一則訊息，got %#v", queued)
	}
	if !strings.Contains(queued[0].Content, "父任務結論") || !strings.Contains(queued[0].Content, "結論是權杖過期") {
		t.Fatalf("第一則訊息應帶入父任務結論，got %q", queued[0].Content)
	}
	if strings.Contains(queued[0].Content, "父任務裡不該被複製的對話") {
		t.Fatal("繼承不可複製父任務對話")
	}
	hasUser, err := database.SessionHasUserMessage(childSession.ID)
	if err != nil {
		t.Fatal(err)
	}
	if hasUser {
		t.Fatal("新會話在送出前不該已有使用者訊息")
	}
}

func TestScheduleTasksTitleOnlyIncludesTitle(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/title.db")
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
		RoomID: room.ID, SessionID: session.ID, Title: "只填標題", AgentType: "claude",
		WorkDir: session.WorkDir, Phase: taskrules.PhaseQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	queued, err := database.ListQueuedMessages(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || !strings.Contains(queued[0].Content, "只填標題") {
		t.Fatalf("只有標題時第一則訊息要含標題，got %#v", queued)
	}
}

func TestScheduleTasksResumesWhenSessionHasHistory(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/resume.db")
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
	if err := database.AddMessage(session.ID, "user", "先前做過", ""); err != nil {
		t.Fatal(err)
	}
	task, err := database.CreateTask(db.Task{
		RoomID: room.ID, SessionID: session.ID, Title: "重開", Goal: "重開", AgentType: "claude",
		WorkDir: session.WorkDir, Phase: taskrules.PhaseQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(session.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	paused, err := database.QueuePaused(session.ID)
	if err != nil || paused {
		t.Fatalf("重新開始應解除暫停 paused=%v err=%v", paused, err)
	}
	queued, err := database.ListQueuedMessages(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || queued[0].Content != taskResumePrompt {
		t.Fatalf("已有對話應改送繼續訊息，got %#v", queued)
	}
}

func TestRecoverInterruptedTasksKeepsExistingQueue(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/recover-queue.db")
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
		RoomID: room.ID, SessionID: session.ID, Title: "佇列中", Goal: "佇列中", AgentType: "claude",
		WorkDir: session.WorkDir, Phase: taskrules.PhaseActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(session.ID, "第一則還在排隊", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := RecoverInterruptedTasks(database); err != nil {
		t.Fatal(err)
	}
	n, err := database.CountQueuedMessages(session.ID)
	if err != nil || n != 1 {
		t.Fatalf("已在佇列的第一則不該再排一次 n=%d err=%v", n, err)
	}
}

func TestTaskSessionsToWakeSkipsPausedQueue(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/wake.db")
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
		RoomID: room.ID, SessionID: session.ID, Title: "暫停", Goal: "暫停", AgentType: "claude",
		WorkDir: session.WorkDir, Phase: taskrules.PhaseActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(session.ID, "等一下", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(session.ID, true); err != nil {
		t.Fatal(err)
	}
	ids, err := TaskSessionsToWake(database)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 {
		t.Fatalf("暫停中的任務不該被喚醒：%v", ids)
	}
}

func TestScheduleTasksCountsBusyQueuedSession(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/busy.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	busy, err := database.CreateSession("claude 1", "", dir, "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	waiting, err := database.CreateSession("claude 2", "", dir, "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	first, err := database.CreateTask(db.Task{
		RoomID: room.ID, SessionID: busy.ID, Title: "先", Goal: "先", AgentType: "claude",
		WorkDir: dir, Phase: taskrules.PhaseQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := database.CreateTask(db.Task{
		RoomID: room.ID, SessionID: waiting.ID, Title: "後", Goal: "後", AgentType: "claude",
		WorkDir: dir, Phase: taskrules.PhaseQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(busy.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(waiting.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(busy.ID, db.SessionStatusRunning); err != nil {
		t.Fatal(err)
	}
	wake, err := ScheduleTasks(database)
	if err != nil {
		t.Fatal(err)
	}
	if len(wake) != 0 {
		t.Fatalf("同資料夾已有執行中會話時不該再開：%v", wake)
	}
	got, err := database.GetTask(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != taskrules.PhaseQueued {
		t.Fatalf("第二個應繼續排隊，got %s", got.Phase)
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

func TestApplyTaskLimitsStartsWaitingAndKeepsRunning(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/limits.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	t.Cleanup(func() { SetTaskLimits(taskrules.Limits{Global: 3, PerAgent: 2}) })
	SetTaskLimits(taskrules.Limits{Global: 3, PerAgent: 2})

	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 5)
	agents := []string{"claude", "claude", "cursor", "codex", "kiro"}
	for i := 0; i < 5; i++ {
		session, err := database.CreateSession(fmt.Sprintf("%s %d", agents[i], i+1), "", t.TempDir(), "default", agents[i], nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		task, err := database.CreateTask(db.Task{
			RoomID: room.ID, SessionID: session.ID, Title: fmt.Sprintf("t%d", i+1), Goal: "做",
			AgentType: agents[i], WorkDir: session.WorkDir, Phase: taskrules.PhaseQueued,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
	}
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	if got := countTasksInPhase(t, database, ids, taskrules.PhaseActive); got != 3 {
		t.Fatalf("預設上限應先開 3 個，got %d", got)
	}

	ApplyTaskLimits(5, 5)
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	if got := countTasksInPhase(t, database, ids, taskrules.PhaseActive); got != 5 {
		t.Fatalf("調高後不重開也應開到 5 個，got %d", got)
	}

	ApplyTaskLimits(1, 1)
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	if got := countTasksInPhase(t, database, ids, taskrules.PhaseActive); got != 5 {
		t.Fatalf("調低不可中斷已在跑的任務，got %d", got)
	}
}

func TestScheduleTasksSameFolderStillSerialWhenLimitsRaised(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/same-folder.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	t.Cleanup(func() { SetTaskLimits(taskrules.Limits{Global: 3, PerAgent: 2}) })
	SetTaskLimits(taskrules.Limits{Global: 5, PerAgent: 5})

	room, err := database.CreateRoom("任務", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ids := make([]string, 5)
	for i := 0; i < 5; i++ {
		session, err := database.CreateSession(fmt.Sprintf("claude %d", i+1), "", dir, "default", "claude", nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		task, err := database.CreateTask(db.Task{
			RoomID: room.ID, SessionID: session.ID, Title: fmt.Sprintf("同夾 %d", i+1), Goal: "做",
			AgentType: "claude", WorkDir: dir, Phase: taskrules.PhaseQueued,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
	}
	if _, err := ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	if got := countTasksInPhase(t, database, ids, taskrules.PhaseActive); got != 1 {
		t.Fatalf("同資料夾即使上限 5 仍一次只跑一個，got %d", got)
	}
}

func TestTaskLimitsConcurrentReadWrite(t *testing.T) {
	t.Cleanup(func() { SetTaskLimits(taskrules.Limits{Global: 3, PerAgent: 2}) })
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			SetTaskLimits(taskrules.Limits{Global: 1 + n%20, PerAgent: 1 + n%20})
		}(i)
		go func() {
			defer wg.Done()
			_ = currentTaskLimits()
		}()
	}
	wg.Wait()
}

func countTasksInPhase(t *testing.T, database *db.DB, ids []string, phase string) int {
	t.Helper()
	n := 0
	for _, id := range ids {
		task, err := database.GetTask(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.Phase == phase {
			n++
		}
	}
	return n
}
