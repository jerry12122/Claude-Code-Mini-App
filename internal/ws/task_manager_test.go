package ws

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

func taskDefaultsJSON(t *testing.T, values map[string]string) string {
	t.Helper()
	raw, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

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
	dir := t.TempDir()
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"agent_type": "codex", "model": "gpt", "work_dir": dir})); err != nil {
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
	if session.AgentType != "claude" {
		t.Fatalf("自動總管應固定 Claude，got %q", session.AgentType)
	}
	if session.WorkDir != dir {
		t.Fatalf("總管資料夾 = %q", session.WorkDir)
	}
	if session.Model != "" {
		t.Fatalf("空間預設是 codex 時不該把模型套到 Claude 總管：%q", session.Model)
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

func TestCreateRoomTaskManagerCapsPermissionAndDefaultModelMismatch(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/manager-perm.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"agent_type": "claude", "model": "opus", "effort": "high", "work_dir": dir})); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdatePermissionMode(pm, "default"); err != nil {
		t.Fatal(err)
	}
	task, err := CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "修登入", Goal: "找出原因", AgentType: "codex", PermissionMode: "bypassPermissions",
		WorkDir: dir, CreatedBy: db.TaskCreatedByManager, FromManager: true,
		Specified: map[string]struct{}{"agent_type": {}, "permission_mode": {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.PermissionMode == "bypassPermissions" {
		t.Fatalf("總管 default 要求跳過授權應被壓下來：%+v", task)
	}
	if task.Model != "" || task.Effort != "" {
		t.Fatalf("agent 與空間預設不同時不該帶預設模型：%+v", task)
	}

	plain, err := CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "用預設", Goal: "找出原因", AgentType: "claude", Model: "",
		WorkDir: dir, Specified: map[string]struct{}{"agent_type": {}, "model": {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Model != "" {
		t.Fatalf("明確選預設模型應保持空白：%+v", plain)
	}

	if err := database.UpdatePermissionMode(pm, "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	skipped, err := CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "跳過", Goal: "找出原因", AgentType: "claude", PermissionMode: "bypassPermissions",
		WorkDir: dir, CreatedBy: db.TaskCreatedByManager, FromManager: true,
		Specified: map[string]struct{}{"agent_type": {}, "permission_mode": {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if skipped.PermissionMode != "bypassPermissions" {
		t.Fatalf("總管跳過授權時任務可以跳過：%+v", skipped)
	}

	if err := database.UpdatePermissionMode(pm, "default"); err != nil {
		t.Fatal(err)
	}
	parent, err := CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "父任務", Goal: "先做", AgentType: "claude", PermissionMode: "bypassPermissions",
		WorkDir: dir, Specified: map[string]struct{}{"agent_type": {}, "permission_mode": {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if parent.PermissionMode != "bypassPermissions" {
		t.Fatalf("使用者自建任務不受總管上限影響：%+v", parent)
	}
	child, err := CreateRoomTask(database, room.ID, CreateRoomTaskInput{
		Title: "子任務", Goal: "接續", ParentID: parent.ID,
		WorkDir: dir, CreatedBy: db.TaskCreatedByManager, FromManager: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if child.PermissionMode == "bypassPermissions" {
		t.Fatalf("父任務權限比總管高時也應壓下來：%+v", child)
	}
}

func TestTaskReportsMergeAndWakeManager(t *testing.T) {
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
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": dir})); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	second := saveActiveResult(t, database, room.ID, "任務乙", "結論乙")
	start := parseTaskResultAt(first.ResultAt, time.Now())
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
	_ = second
}

func TestTaskReportsRecoverMergesOldResults(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/recover-reports.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := saveActiveResult(t, database, room.ID, "舊甲", "結論甲")
	second := saveActiveResult(t, database, room.ID, "舊乙", "結論乙")
	third := saveActiveResult(t, database, room.ID, "舊丙", "結論丙")
	old := time.Now().UTC().Add(-10 * time.Minute).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id IN (?, ?, ?)`, old, first.ID, second.ID, third.ID); err != nil {
		t.Fatal(err)
	}
	got := FlushDueTaskReports(database, time.Now())
	if len(got) != 1 || got[0] != pm {
		t.Fatalf("重啟補送應叫醒一次：%v", got)
	}
	queued, err := database.ListQueuedMessages(pm)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || !strings.Contains(queued[0].Content, "結論甲") || !strings.Contains(queued[0].Content, "結論丙") {
		t.Fatalf("舊結果應合成一則：%v", queued)
	}
}

func TestTaskReportsUseLatestTextAndRetry(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/retry-reports.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	task := saveActiveResult(t, database, room.ID, "任務甲", "舊結論")
	if err := database.SaveTaskResult(task.ID, "新結論"); err != nil {
		t.Fatal(err)
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	start := parseTaskResultAt(fresh.ResultAt, time.Now())
	if _, err := database.Exec(`CREATE TRIGGER reject_task_report BEFORE INSERT ON queued_messages BEGIN SELECT RAISE(ABORT, 'queue unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, start.Add(3*time.Second)); len(got) != 0 {
		t.Fatalf("交付失敗不該叫醒：%v", got)
	}
	still, err := database.GetTask(task.ID)
	if err != nil || still.Reported {
		t.Fatalf("失敗後應保持未回報：%+v %v", still, err)
	}
	if _, err := database.Exec(`DROP TRIGGER reject_task_report`); err != nil {
		t.Fatal(err)
	}
	got := FlushDueTaskReports(database, start.Add(3*time.Second))
	if len(got) != 1 || got[0] != pm {
		t.Fatalf("重試應叫醒總管：%v", got)
	}
	queued, err := database.ListQueuedMessages(pm)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 1 || !strings.Contains(queued[0].Content, "新結論") || strings.Contains(queued[0].Content, "舊結論") {
		t.Fatalf("應送最新結論：%v", queued)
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
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := withPMCore(database, pm, 1, "請派工")
	if !strings.Contains(got, "create_task") || !strings.Contains(got, "continue_task") || !strings.Contains(got, "finish_tasks") || !strings.Contains(got, "不要等待") || !strings.Contains(got, room.ID) {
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
