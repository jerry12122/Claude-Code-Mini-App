package ws

import (
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

func TestEnsureTaskRoomManagerCreatesPM(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/manager.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, `{"agent_type":"claude","work_dir":"`+t.TempDir()+`"}`); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil || again != pm {
		t.Fatalf("應沿用同一位總管 %s %s %v", pm, again, err)
	}
	session, err := database.GetSession(pm)
	if err != nil {
		t.Fatal(err)
	}
	if session.Name != "總管" {
		t.Fatalf("總管名稱 = %q", session.Name)
	}
	taskID, err := database.SessionTaskID(pm)
	if err != nil || taskID != "" {
		t.Fatalf("總管不該標成任務會話：%q %v", taskID, err)
	}
}

func TestCreateRoomTaskFromManagerRequiresAgent(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/manager-create.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, `{}`); err != nil {
		t.Fatal(err)
	}
	_, err = CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "修登入", Goal: "找出原因", WorkDir: t.TempDir(), CreatedBy: db.TaskCreatedByManager, FromManager: true,
	})
	if err != ErrTaskNeedAgent {
		t.Fatalf("總管沒有指定 agent 應拒絕，got %v", err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, `{"agent_type":"codex"}`); err != nil {
		t.Fatal(err)
	}
	task, err := CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "修登入", Goal: "找出原因", WorkDir: t.TempDir(), CreatedBy: db.TaskCreatedByManager, FromManager: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.AgentType != "codex" || task.CreatedBy != db.TaskCreatedByManager {
		t.Fatalf("應使用空間預設：%+v", task)
	}
}

func TestTaskReportsMergeAndWakeManager(t *testing.T) {
	resetTaskReportsForTest()
	database, err := db.Open(t.TempDir() + "/reports.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, `{"work_dir":"`+dir+`"}`); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	second := saveActiveResult(t, database, room.ID, "任務乙", "結論乙")
	start := parseTaskResultAt(first.ResultAt, time.Now())
	QueueTaskReport(database, first, start)
	QueueTaskReport(database, second, start.Add(time.Second))
	if got := FlushDueTaskReports(database, start.Add(2*time.Second)); len(got) != 0 {
		t.Fatalf("視窗未到不該交出：%v", got)
	}
	got := FlushDueTaskReports(database, start.Add(3*time.Second))
	if len(got) != 1 || got[0] != pm {
		t.Fatalf("到期應叫醒總管：%v", got)
	}
	queued, err := database.ListQueuedMessages(pm)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 {
		t.Fatalf("應合成一則回報：%v", queued)
	}
	if !strings.Contains(queued[0].Content, "結論甲") || !strings.Contains(queued[0].Content, "結論乙") {
		t.Fatalf("合併內容不完整：%s", queued[0].Content)
	}
	if queued[0].Author != db.TaskReportAuthorPref+room.ID {
		t.Fatalf("author = %q", queued[0].Author)
	}
	fresh, err := database.GetTask(first.ID)
	if err != nil || !fresh.Reported {
		t.Fatalf("應標記已回報：%+v %v", fresh, err)
	}
}

func TestTaskManagerPromptSkipsWorkroomSkill(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/prompt.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, `{}`); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := withPMCore(database, pm, 1, "請派工")
	if !strings.Contains(got, "create_task") || !strings.Contains(got, "不要等待") {
		t.Fatalf("總管指示不完整：%s", got)
	}
	if strings.Contains(got, "PM短規則") {
		t.Fatalf("任務總管不該套用工作室 PM 規則：%s", got)
	}
}

func saveActiveResult(t *testing.T, database *db.DB, roomID, title, result string) *db.Task {
	t.Helper()
	session, err := database.CreateSession(title, "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	task, err := database.CreateTask(db.Task{
		RoomID: roomID, SessionID: session.ID, Title: title, Goal: title, AgentType: "claude",
		WorkDir: session.WorkDir, Phase: taskrules.PhaseActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SaveTaskResult(task.ID, result); err != nil {
		t.Fatal(err)
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	return fresh
}
