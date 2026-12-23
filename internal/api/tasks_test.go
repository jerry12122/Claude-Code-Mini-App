package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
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

	status, body = taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"agent_type": "codex"}})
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
		t.Fatalf("任務會話不該出現在一般列表：%v", sessions)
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

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks"})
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

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{"name": "任務空間", "mode": "tasks"})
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
