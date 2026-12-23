package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func TestTasksAPICreateListAndRevision(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Get("/rooms", rooms.List)
	app.Get("/rooms/:id", rooms.Get)
	app.Get("/rooms/:id/tasks", tasks.List)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Get("/tasks/:id", tasks.Get)
	app.Post("/tasks/:id/cancel", tasks.Cancel)
	app.Post("/tasks/:id/done", tasks.Done)
	app.Post("/tasks/:id/reopen", tasks.Reopen)
	app.Get("/sessions", NewSessionHandler(database).List)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "舊工作室"})
	if status != 201 {
		t.Fatalf("建立工作室 %d %s", status, body)
	}
	var workroom map[string]any
	if err := json.Unmarshal(body, &workroom); err != nil {
		t.Fatal(err)
	}
	if workroom["mode"] != "workroom" {
		t.Fatalf("預設 mode = %v", workroom["mode"])
	}

	status, body = taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"agent_type": "codex", "work_dir": t.TempDir()}})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	if room["mode"] != "tasks" {
		t.Fatalf("mode = %v", room["mode"])
	}
	roomID := room["id"].(string)

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "修登入", "goal": "找出原因", "agent_type": "claude", "work_dir": t.TempDir(),
	})
	if status != 201 {
		t.Fatalf("建立任務 %d %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created["phase"] != "queued" || created["state"] != "queued" {
		t.Fatalf("新建任務應排隊：%v", created)
	}
	if created["session_id"] == "" || created["session"] == nil {
		t.Fatalf("應帶回 session：%v", created)
	}
	agents, _ := created["agents"].([]any)
	if len(agents) != 1 {
		t.Fatalf("應有一位成員：%v", created["agents"])
	}

	status, body = taskDo(t, app, "GET", "/sessions", nil)
	if status != 200 {
		t.Fatalf("sessions %d %s", status, body)
	}
	var sessions []map[string]any
	if err := json.Unmarshal(body, &sessions); err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 0 {
		t.Fatalf("一般列表不該出現總管或任務會話：%v", sessions)
	}

	status, body = taskDo(t, app, "GET", "/rooms/"+roomID, nil)
	if status != 200 {
		t.Fatalf("讀取任務空間 %d %s", status, body)
	}
	var detail map[string]any
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatal(err)
	}
	manager, _ := detail["manager_session"].(map[string]any)
	if manager["id"] == "" || manager["work_dir"] == "" || manager["permission_mode"] == "" {
		t.Fatalf("任務空間應回完整總管會話：%v", detail["manager_session"])
	}

	status, body = taskDo(t, app, "GET", "/rooms", nil)
	if status != 200 {
		t.Fatalf("列表空間 %d %s", status, body)
	}
	var roomList []map[string]any
	if err := json.Unmarshal(body, &roomList); err != nil {
		t.Fatal(err)
	}
	var listedRoom map[string]any
	for _, item := range roomList {
		if item["id"] == roomID {
			listedRoom = item
		}
	}
	if listedRoom["needs_you"] == nil || listedRoom["unread"] == nil {
		t.Fatalf("任務空間列表應含 needs_you 與 unread：%v", listedRoom)
	}

	status, body = taskDo(t, app, "GET", "/rooms/"+roomID+"/tasks", nil)
	if status != 200 {
		t.Fatalf("list %d %s", status, body)
	}
	var listed map[string]any
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	if listed["needs_you"] == nil || listed["unread"] == nil {
		t.Fatalf("列表應含 needs_you 與 unread：%v", listed)
	}

	taskID := created["id"].(string)
	revision := int(created["revision"].(float64))
	status, body = taskDo(t, app, "POST", "/tasks/"+taskID+"/cancel", map[string]any{"revision": revision + 9})
	if status != 409 {
		t.Fatalf("revision 不合應 409，got %d %s", status, body)
	}
	status, body = taskDo(t, app, "POST", "/tasks/"+taskID+"/cancel", map[string]any{"revision": revision})
	if status != 200 {
		t.Fatalf("cancel %d %s", status, body)
	}
	var stopped map[string]any
	if err := json.Unmarshal(body, &stopped); err != nil {
		t.Fatal(err)
	}
	if stopped["phase"] != "stopped" || stopped["state"] != "stopped" {
		t.Fatalf("cancel 後應停止：%v", stopped)
	}

	status, _ = taskDo(t, app, "POST", "/rooms/"+workroom["id"].(string)+"/tasks", map[string]any{
		"title": "不該建立", "work_dir": t.TempDir(),
	})
	if status != 400 {
		t.Fatalf("舊工作室不該能建任務，got %d", status)
	}
}

func TestTasksAPICancelAfterIdleKeepsStopped(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Post("/tasks/:id/cancel", tasks.Cancel)
	app.Get("/tasks/:id", tasks.Get)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()}})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/rooms/"+room["id"].(string)+"/tasks", map[string]any{
		"title": "修登入", "goal": "找出原因", "agent_type": "claude", "work_dir": t.TempDir(),
	})
	if status != 201 {
		t.Fatalf("建立任務 %d %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	taskID := created["id"].(string)
	if _, err := database.SetTaskPhase(taskID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveTaskResult(taskID, "先寫入結論"); err != nil {
		t.Fatal(err)
	}
	fresh, err := database.GetTask(taskID)
	if err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/tasks/"+taskID+"/cancel", map[string]any{"revision": fresh.Revision})
	if status != 200 {
		t.Fatalf("結論寫入後仍應能停止 %d %s", status, body)
	}
	var stopped map[string]any
	if err := json.Unmarshal(body, &stopped); err != nil {
		t.Fatal(err)
	}
	if stopped["phase"] != "stopped" {
		t.Fatalf("停止後應為 stopped：%v", stopped)
	}
}

func TestTasksAPIReopenClearsResultAndUnpauses(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Post("/tasks/:id/cancel", tasks.Cancel)
	app.Post("/tasks/:id/reopen", tasks.Reopen)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()}})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/rooms/"+room["id"].(string)+"/tasks", map[string]any{
		"title": "修登入", "goal": "找出原因", "agent_type": "claude", "work_dir": t.TempDir(),
	})
	if status != 201 {
		t.Fatalf("建立任務 %d %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	taskID := created["id"].(string)
	sessionID := created["session_id"].(string)
	if _, err := database.SetTaskPhase(taskID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveTaskResult(taskID, "舊結論"); err != nil {
		t.Fatal(err)
	}
	fresh, err := database.GetTask(taskID)
	if err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/tasks/"+taskID+"/cancel", map[string]any{"revision": fresh.Revision})
	if status != 200 {
		t.Fatalf("cancel %d %s", status, body)
	}
	var stopped map[string]any
	if err := json.Unmarshal(body, &stopped); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(sessionID, "停之前排著的訊息", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(sessionID, true); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/tasks/"+taskID+"/reopen", map[string]any{"revision": int(stopped["revision"].(float64))})
	if status != 200 {
		t.Fatalf("reopen %d %s", status, body)
	}
	var reopened map[string]any
	if err := json.Unmarshal(body, &reopened); err != nil {
		t.Fatal(err)
	}
	if reopened["phase"] != "queued" || reopened["result_text"] != "" {
		t.Fatalf("重新打開應清掉舊結論並回到排隊：%v", reopened)
	}
	paused, err := database.QueuePaused(sessionID)
	if err != nil || paused {
		t.Fatalf("重新打開應解除佇列暫停 paused=%v err=%v", paused, err)
	}
}

func TestTasksAPIInheritParentSettings(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Get("/tasks/:id", tasks.Get)
	app.Get("/sessions", NewSessionHandler(database).List)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()}})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	roomID := room["id"].(string)
	dir := t.TempDir()
	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "先查原因", "goal": "找出登入失敗", "agent_type": "claude", "model": "opus",
		"effort": "high", "permission_mode": "acceptEdits", "work_dir": dir, "branch": "feat-login",
	})
	if status != 201 {
		t.Fatalf("建立父任務 %d %s", status, body)
	}
	var parent map[string]any
	if err := json.Unmarshal(body, &parent); err != nil {
		t.Fatal(err)
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "接著修", "parent_id": parent["id"],
	})
	if status != 201 {
		t.Fatalf("繼承建立 %d %s", status, body)
	}
	var child map[string]any
	if err := json.Unmarshal(body, &child); err != nil {
		t.Fatal(err)
	}
	if child["parent_id"] != parent["id"] {
		t.Fatalf("parent_id = %v", child["parent_id"])
	}
	if child["session_id"] == parent["session_id"] {
		t.Fatal("繼承應開新會話，不可沿用父任務會話")
	}
	if child["agent_type"] != "claude" || child["model"] != "opus" || child["effort"] != "high" {
		t.Fatalf("應沿用 agent／模型／思考強度：%v", child)
	}
	if child["permission_mode"] != "acceptEdits" || child["work_dir"] != dir || child["branch"] != "feat-login" {
		t.Fatalf("應沿用權限／資料夾／分支：%v", child)
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "改用 Codex", "parent_id": parent["id"], "agent_type": "codex", "model": "",
	})
	if status != 201 {
		t.Fatalf("覆寫 agent %d %s", status, body)
	}
	var overridden map[string]any
	if err := json.Unmarshal(body, &overridden); err != nil {
		t.Fatal(err)
	}
	if overridden["agent_type"] != "codex" || overridden["model"] != "" {
		t.Fatalf("有指定的設定不該被父任務蓋掉：%v", overridden)
	}
	if overridden["work_dir"] != dir {
		t.Fatalf("沒指定的資料夾仍應沿用：%v", overridden)
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "只換 Codex", "parent_id": parent["id"], "agent_type": "codex",
	})
	if status != 201 {
		t.Fatalf("只換 agent %d %s", status, body)
	}
	var switched map[string]any
	if err := json.Unmarshal(body, &switched); err != nil {
		t.Fatal(err)
	}
	if switched["agent_type"] != "codex" || switched["model"] != "" || switched["effort"] != "" {
		t.Fatalf("換 agent 且沒帶模型／思考強度時應改用預設：%v", switched)
	}
	if switched["permission_mode"] != "default" {
		t.Fatalf("父任務權限對 Codex 無效時應退回 default：%v", switched)
	}

	if err := database.UpdateModel(parent["session_id"].(string), "sonnet"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateEffort(parent["session_id"].(string), "low"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdatePermissionMode(parent["session_id"].(string), "bypassPermissions"); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "沿用目前會話", "parent_id": parent["id"],
	})
	if status != 201 {
		t.Fatalf("沿用會話設定 %d %s", status, body)
	}
	var live map[string]any
	if err := json.Unmarshal(body, &live); err != nil {
		t.Fatal(err)
	}
	if live["model"] != "sonnet" || live["effort"] != "low" || live["permission_mode"] != "bypassPermissions" {
		t.Fatalf("應沿用父任務會話目前的模型／思考強度／權限：%v", live)
	}

	otherDir := t.TempDir()
	gitDir := filepath.Join(otherDir, ".git")
	if err := os.Mkdir(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/other-branch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "換資料夾", "parent_id": parent["id"], "work_dir": otherDir,
	})
	if status != 201 {
		t.Fatalf("換資料夾 %d %s", status, body)
	}
	var moved map[string]any
	if err := json.Unmarshal(body, &moved); err != nil {
		t.Fatal(err)
	}
	if moved["work_dir"] != otherDir {
		t.Fatalf("應使用新資料夾：%v", moved)
	}
	if moved["branch"] == "feat-login" {
		t.Fatalf("換資料夾後不該沿用舊分支：%v", moved)
	}
	if moved["branch"] != "other-branch" {
		t.Fatalf("換資料夾後應讀新資料夾的分支：%v", moved)
	}

	status, body = taskDo(t, app, "GET", "/sessions", nil)
	if status != 200 {
		t.Fatalf("sessions %d %s", status, body)
	}
	var sessions []map[string]any
	if err := json.Unmarshal(body, &sessions); err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 0 {
		t.Fatalf("繼承後一般列表不該出現總管或任務會話：%v", sessions)
	}

	status, _ = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "沒有父任務", "parent_id": "missing-parent",
	})
	if status != 400 {
		t.Fatalf("不存在的父任務應 400，got %d", status)
	}

	status, body = taskDo(t, app, "POST", "/rooms", map[string]any{"name": "另一個空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()}})
	if status != 201 {
		t.Fatalf("建立另一空間 %d %s", status, body)
	}
	var other map[string]any
	if err := json.Unmarshal(body, &other); err != nil {
		t.Fatal(err)
	}
	status, _ = taskDo(t, app, "POST", "/rooms/"+other["id"].(string)+"/tasks", map[string]any{
		"title": "跨空間繼承", "parent_id": parent["id"],
	})
	if status != 400 {
		t.Fatalf("跨空間父任務應 400，got %d", status)
	}
}

func TestScheduleTasksStartsQueuedAndHonorsFolder(t *testing.T) {
	database := testDB(t)
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, "{}"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	first := mustTaskWithSession(t, database, room.ID, "先", dir)
	second := mustTaskWithSession(t, database, room.ID, "後", dir)
	// 同一秒建立時，不能改依 UUID 排序，否則 Windows CI 會先啟動後建立的任務。
	if _, err := database.Exec(`UPDATE tasks SET created_at = '2026-12-23 03:44:41' WHERE id IN (?, ?)`, first.ID, second.ID); err != nil {
		t.Fatal(err)
	}

	wake, err := ws.ScheduleTasks(database)
	if err != nil {
		t.Fatal(err)
	}
	if len(wake) != 1 || wake[0] != first.SessionID {
		t.Fatalf("同資料夾應只啟動第一個，wake=%v", wake)
	}
	got, err := database.GetTask(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != "active" {
		t.Fatalf("第一個應 active，got %s", got.Phase)
	}
	queued, err := database.GetTask(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if queued.Phase != "queued" {
		t.Fatalf("第二個應繼續排隊，got %s", queued.Phase)
	}
	n, err := database.CountQueuedMessages(first.SessionID)
	if err != nil || n != 1 {
		t.Fatalf("第一則訊息應已入列 n=%d err=%v", n, err)
	}
	wake, err = ws.ScheduleTasks(database)
	if err != nil {
		t.Fatal(err)
	}
	if len(wake) != 0 {
		t.Fatalf("第一個尚未寫入結論前，同資料夾不該再開：%v", wake)
	}
}

func mustTaskWithSession(t *testing.T, database *db.DB, roomID, title, dir string) *db.Task {
	t.Helper()
	session, err := ws.CreateSession(database, db.Session{Name: title, WorkDir: dir, AgentType: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := database.CreateTask(db.Task{
		RoomID: roomID, SessionID: session.ID, Title: title, Goal: title, UserText: title,
		AgentType: "claude", WorkDir: dir, Phase: "queued",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTasksAPIDefaultsAndSpecifiedEmptyModel(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Put("/rooms/:id", rooms.Update)
	app.Get("/rooms/:id", rooms.Get)
	app.Post("/rooms/:id/tasks", tasks.Create)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks"})
	if status != 400 {
		t.Fatalf("沒有預設資料夾應 400，got %d %s", status, body)
	}
	dir := t.TempDir()
	status, body = taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks",
		"task_defaults": map[string]any{"work_dir": dir, "agent_type": "claude", "model": "opus"},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	roomID := room["id"].(string)
	next := t.TempDir()
	status, body = taskDo(t, app, "PUT", "/rooms/"+roomID, map[string]any{
		"task_defaults": map[string]any{"work_dir": next, "agent_type": "claude", "model": "sonnet"},
	})
	if status != 200 {
		t.Fatalf("更新預設 %d %s", status, body)
	}
	status, body = taskDo(t, app, "GET", "/rooms/"+roomID, nil)
	if status != 200 {
		t.Fatalf("讀取空間 %d %s", status, body)
	}
	var saved map[string]any
	if err := json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	defaults, _ := saved["task_defaults"].(map[string]any)
	if defaults["work_dir"] != next || defaults["model"] != "sonnet" {
		t.Fatalf("預設值沒寫入：%v", saved["task_defaults"])
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "明確預設模型", "agent_type": "claude", "model": "", "work_dir": next,
	})
	if status != 201 {
		t.Fatalf("建立任務 %d %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created["model"] != "" {
		t.Fatalf("明確空模型不該套空間預設：%v", created)
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "換 Codex", "agent_type": "codex", "work_dir": next,
	})
	if status != 201 {
		t.Fatalf("建立 Codex 任務 %d %s", status, body)
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created["model"] != "" {
		t.Fatalf("agent 不同不該帶空間預設模型：%v", created)
	}
}

func taskDo(t *testing.T, app *fiber.App, method, path string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := app.Test(req, 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}
