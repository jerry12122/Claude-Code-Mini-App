package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func TestTasksAPIDeleteRemovesTaskSessionAndKeepsFiles(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	kicked := 0
	tasks.Kick = func() { kicked++; _, _ = ws.ScheduleTasks(database) }
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Get("/tasks/:id", tasks.Get)
	app.Get("/rooms/:id/tasks", tasks.List)
	app.Delete("/tasks/:id", tasks.Delete)

	dir := t.TempDir()
	marker := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(marker, []byte("stay"), 0o644); err != nil {
		t.Fatal(err)
	}
	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": dir},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	roomID := room["id"].(string)

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "先做", "work_dir": dir, "agent_type": "claude",
	})
	if status != 201 {
		t.Fatalf("建立父任務 %d %s", status, body)
	}
	var parent map[string]any
	if err := json.Unmarshal(body, &parent); err != nil {
		t.Fatal(err)
	}
	parentID := parent["id"].(string)
	sessionID := parent["session_id"].(string)
	if _, err := database.CreatePendingMessage(sessionID); err != nil {
		t.Fatal(err)
	}
	share, err := database.CreateShare(sessionID, db.ShareRoleViewer, db.ShareModeLive, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "接著做", "work_dir": dir, "agent_type": "claude", "parent_id": parentID,
	})
	if status != 201 {
		t.Fatalf("建立接續任務 %d %s", status, body)
	}
	var child map[string]any
	if err := json.Unmarshal(body, &child); err != nil {
		t.Fatal(err)
	}

	status, _ = taskDo(t, app, "DELETE", "/tasks/"+parentID, nil)
	if status != 204 {
		t.Fatalf("刪除任務應 204，got %d", status)
	}
	if kicked == 0 {
		t.Fatal("刪除後應重新排程")
	}
	status, _ = taskDo(t, app, "GET", "/tasks/"+parentID, nil)
	if status != 404 {
		t.Fatalf("刪除後任務應不存在，got %d", status)
	}
	if _, err := database.GetSession(sessionID); err == nil {
		t.Fatal("任務會話應一併刪除")
	}
	n, err := database.CountQueuedMessages(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("佇列應清空，got %d", n)
	}
	gotShare, err := database.GetShare(share.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !gotShare.Revoked {
		t.Fatal("分享連結應撤銷")
	}
	freshChild, err := database.GetTask(child["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if freshChild.ParentID != "" {
		t.Fatalf("接續任務的 parent_id 應清掉，got %q", freshChild.ParentID)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("工作資料夾檔案不該被刪：%v", err)
	}
	status, body = taskDo(t, app, "GET", "/tasks/"+freshChild.ID, nil)
	if status != 200 {
		t.Fatalf("子任務應仍可打開 %d %s", status, body)
	}
}

func TestTasksAPIDeleteRejectsMCPAgent(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("mcp_agent", true)
		return c.Next()
	})
	app.Post("/rooms", rooms.Create)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Delete("/tasks/:id", tasks.Delete)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "POST", "/rooms/"+room["id"].(string)+"/tasks", map[string]any{
		"title": "不能刪", "work_dir": t.TempDir(),
	})
	if status != 201 {
		t.Fatalf("建立任務 %d %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "DELETE", "/tasks/"+created["id"].(string), nil)
	if status != 403 {
		t.Fatalf("MCP 刪任務應 403，got %d %s", status, body)
	}
	if _, err := database.GetTask(created["id"].(string)); err != nil {
		t.Fatal("被拒後任務應還在")
	}
}

func TestTasksAPIDeleteRunningStartsNextInFolder(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	tasks.Kick = func() { _, _ = ws.ScheduleTasks(database) }
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Delete("/tasks/:id", tasks.Delete)

	dir := t.TempDir()
	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": dir},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	first := mustTaskWithSession(t, database, room["id"].(string), "先跑", dir)
	second := mustTaskWithSession(t, database, room["id"].(string), "後跑", dir)
	if _, err := database.SetTaskPhase(first.ID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(first.SessionID, db.SessionStatusRunning); err != nil {
		t.Fatal(err)
	}

	status, _ = taskDo(t, app, "DELETE", "/tasks/"+first.ID, nil)
	if status != 204 {
		t.Fatalf("刪除執行中任務 %d", status)
	}
	got, err := database.GetTask(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != "active" {
		t.Fatalf("同資料夾下一個應開始，phase=%s", got.Phase)
	}
}

func TestTasksAPIDeleteWaitsForTurnFinish(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Delete("/tasks/:id", tasks.Delete)
	app.Delete("/rooms/:id", rooms.Delete)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	task := mustTaskWithSession(t, database, room["id"].(string), "收尾中", t.TempDir())
	if _, err := database.SetTaskPhase(task.ID, "active"); err != nil {
		t.Fatal(err)
	}
	release := ws.HoldTaskTurn(task.SessionID)
	defer release()

	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("DELETE", "/tasks/"+task.ID, nil)
		resp, err := app.Test(req, 8000)
		if err != nil {
			done <- 0
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		done <- resp.StatusCode
	}()

	time.Sleep(150 * time.Millisecond)
	if _, err := database.GetTask(task.ID); err != nil {
		t.Fatal("回合尚未收尾時不該先刪任務")
	}
	if _, err := database.GetSession(task.SessionID); err != nil {
		t.Fatal("回合尚未收尾時不該先刪會話")
	}
	held, err := database.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if held.Phase != "active" {
		t.Fatalf("收尾前應維持 active 以佔住資料夾，phase=%s", held.Phase)
	}
	release()
	select {
	case status := <-done:
		if status != 204 {
			t.Fatalf("收尾後刪除應成功，got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("收尾後刪除沒有返回")
	}
	if _, err := database.GetTask(task.ID); err == nil {
		t.Fatal("收尾後任務應已刪除")
	}
}

func TestTasksAPIDeleteRunningHoldsFolderUntilTurnFinishes(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Delete("/tasks/:id", tasks.Delete)

	dir := t.TempDir()
	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": dir},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	first := mustTaskWithSession(t, database, room["id"].(string), "先跑", dir)
	second := mustTaskWithSession(t, database, room["id"].(string), "後跑", dir)
	if _, err := database.SetTaskPhase(first.ID, "active"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(first.SessionID, db.SessionStatusRunning); err != nil {
		t.Fatal(err)
	}
	release := ws.HoldTaskTurn(first.SessionID)
	defer release()

	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("DELETE", "/tasks/"+first.ID, nil)
		resp, err := app.Test(req, 8000)
		if err != nil {
			done <- 0
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		done <- resp.StatusCode
	}()

	time.Sleep(150 * time.Millisecond)
	if _, err := ws.ScheduleTasks(database); err != nil {
		t.Fatal(err)
	}
	held, err := database.GetTask(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if held.Phase != "queued" {
		t.Fatalf("收尾前同資料夾下一個不該開始，phase=%s", held.Phase)
	}
	release()
	select {
	case status := <-done:
		if status != 204 {
			t.Fatalf("收尾後刪除應成功，got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("收尾後刪除沒有返回")
	}
}

func TestTasksAPIDeleteAfterStopStillWaitsForTurn(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Delete("/tasks/:id", tasks.Delete)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	task := mustTaskWithSession(t, database, room["id"].(string), "先停再刪", t.TempDir())
	if _, err := database.SetTaskPhase(task.ID, "active"); err != nil {
		t.Fatal(err)
	}
	release := ws.HoldTaskTurn(task.SessionID)
	defer release()
	ws.InterruptTaskSession(database, task.SessionID)

	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("DELETE", "/tasks/"+task.ID, nil)
		resp, err := app.Test(req, 8000)
		if err != nil {
			done <- 0
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		done <- resp.StatusCode
	}()

	time.Sleep(150 * time.Millisecond)
	if _, err := database.GetTask(task.ID); err != nil {
		t.Fatal("先停止後刪除，回合尚未收尾時不該先刪任務")
	}
	release()
	select {
	case status := <-done:
		if status != 204 {
			t.Fatalf("收尾後刪除應成功，got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("收尾後刪除沒有返回")
	}
}

func TestTasksAPIDeleteStartedQueuedUsesLatestSession(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Delete("/tasks/:id", tasks.Delete)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	task := mustTaskWithSession(t, database, room["id"].(string), "剛被啟動", t.TempDir())
	started, ok, err := database.StartQueuedTask(task.ID)
	if err != nil || !ok {
		t.Fatalf("啟動排隊任務 ok=%v err=%v", ok, err)
	}
	release := ws.HoldTaskTurn(started.SessionID)
	defer release()

	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("DELETE", "/tasks/"+task.ID, nil)
		resp, err := app.Test(req, 8000)
		if err != nil {
			done <- 0
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		done <- resp.StatusCode
	}()

	time.Sleep(150 * time.Millisecond)
	held, err := database.GetTask(task.ID)
	if err != nil {
		t.Fatal("剛啟動的任務在收尾前不該被刪")
	}
	if held.Phase != "active" {
		t.Fatalf("已啟動的任務不該被蓋成 stopped，phase=%s", held.Phase)
	}
	release()
	select {
	case status := <-done:
		if status != 204 {
			t.Fatalf("收尾後刪除應成功，got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("收尾後刪除沒有返回")
	}
}

func TestRoomsAPIDeleteWaitsForTaskTurn(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Delete("/rooms/:id", rooms.Delete)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "任務空間", "mode": "tasks", "task_defaults": map[string]any{"work_dir": t.TempDir()},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	task := mustTaskWithSession(t, database, room["id"].(string), "空間收尾", t.TempDir())
	release := ws.HoldTaskTurn(task.SessionID)
	defer release()

	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest("DELETE", "/rooms/"+room["id"].(string), nil)
		resp, err := app.Test(req, 8000)
		if err != nil {
			done <- 0
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		done <- resp.StatusCode
	}()

	time.Sleep(150 * time.Millisecond)
	if _, err := database.GetRoom(room["id"].(string)); err != nil {
		t.Fatal("任務回合尚未收尾時不該先刪空間")
	}
	ws.InterruptTaskSession(database, task.SessionID)
	time.Sleep(80 * time.Millisecond)
	if _, err := database.GetRoom(room["id"].(string)); err != nil {
		t.Fatal("先停止後刪空間，回合尚未收尾時不該先刪")
	}
	release()
	select {
	case status := <-done:
		if status != 204 {
			t.Fatalf("收尾後刪空間應成功，got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("收尾後刪空間沒有返回")
	}
}
