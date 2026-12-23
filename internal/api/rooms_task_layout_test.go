package api

import (
	"encoding/json"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func TestTaskRoomLayoutAPIsHideManagerAndKeepLiveModel(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	tasks := NewTasksHandler(database)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)
	app.Get("/rooms", rooms.List)
	app.Get("/rooms/:id", rooms.Get)
	app.Put("/rooms/:id", rooms.Update)
	app.Delete("/rooms/:id", rooms.Delete)
	app.Post("/rooms/:id/tasks", tasks.Create)
	app.Get("/rooms/:id/tasks", tasks.List)
	app.Get("/tasks/:id", tasks.Get)
	app.Get("/sessions", NewSessionHandler(database).List)

	dir := t.TempDir()
	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "版面空間", "mode": "tasks",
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
	manager, _ := room["manager_session"].(map[string]any)
	pmID, _ := manager["id"].(string)
	if pmID == "" || manager["work_dir"] != dir || manager["model"] != "opus" || manager["permission_mode"] == "" {
		t.Fatalf("建立後應帶回完整總管：%v", room["manager_session"])
	}

	status, body = taskDo(t, app, "PUT", "/rooms/"+roomID, map[string]any{
		"name":          "改名後的空間",
		"task_defaults": map[string]any{"work_dir": dir, "agent_type": "claude", "model": "sonnet"},
	})
	if status != 200 {
		t.Fatalf("不送 members 也應能改任務空間：%d %s", status, body)
	}
	var updated map[string]any
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["name"] != "改名後的空間" || updated["pm_id"] != pmID {
		t.Fatalf("改名後總管應維持同一會話：%v", updated)
	}

	status, body = taskDo(t, app, "POST", "/rooms/"+roomID+"/tasks", map[string]any{
		"title": "換模型", "agent_type": "claude", "model": "opus", "work_dir": dir,
	})
	if status != 201 {
		t.Fatalf("建立任務 %d %s", status, body)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	sessionID, _ := created["session_id"].(string)
	if err := database.UpdateModel(sessionID, "sonnet"); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "GET", "/tasks/"+created["id"].(string), nil)
	if status != 200 {
		t.Fatalf("讀任務 %d %s", status, body)
	}
	var detail map[string]any
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatal(err)
	}
	agents, _ := detail["agents"].([]any)
	if len(agents) == 0 {
		t.Fatalf("應有成員：%v", detail)
	}
	agent, _ := agents[0].(map[string]any)
	if agent["model"] != "sonnet" {
		t.Fatalf("目前成員模型應跟會話現值，got %v", agent["model"])
	}

	if _, err := database.UpdateTaskPhaseCAS(created["id"].(string), int(created["revision"].(float64)), "active"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(sessionID, db.SessionStatusAwaitingConfirm); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "GET", "/rooms", nil)
	if status != 200 {
		t.Fatalf("列表 %d %s", status, body)
	}
	var listed []map[string]any
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	var item map[string]any
	for _, row := range listed {
		if row["id"] == roomID {
			item = row
		}
	}
	if item["needs_you"] != float64(1) {
		t.Fatalf("任務等授權時 needs_you 應為 1：%v", item)
	}
	if item["status"] != db.SessionStatusAwaitingConfirm {
		t.Fatalf("狀態應算進任務會話：%v", item["status"])
	}

	if err := database.UpdateSessionStatus(sessionID, db.SessionStatusIdle); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveTaskResult(created["id"].(string), "做完了"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO messages (session_id, role, content, status, is_read) VALUES (?, 'claude', '做完了', 'done', 0)`, sessionID); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "GET", "/rooms", nil)
	if status != 200 {
		t.Fatalf("結果後列表 %d %s", status, body)
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	item = nil
	for _, row := range listed {
		if row["id"] == roomID {
			item = row
		}
	}
	if item["needs_you"] != float64(0) {
		t.Fatalf("處理完後 needs_you 應消失：%v", item)
	}
	if item["unread"] != float64(1) {
		t.Fatalf("還沒看過的結果 unread 應為 1：%v", item)
	}
	status, body = taskDo(t, app, "GET", "/rooms/"+roomID+"/tasks", nil)
	if status != 200 {
		t.Fatalf("任務列表 %d %s", status, body)
	}
	var taskList map[string]any
	if err := json.Unmarshal(body, &taskList); err != nil {
		t.Fatal(err)
	}
	if taskList["unread"] != float64(1) {
		t.Fatalf("任務列表 unread 應與空間列表相同：%v", taskList)
	}
	if err := database.MarkSessionRead(sessionID); err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "GET", "/rooms", nil)
	if status != 200 {
		t.Fatalf("已讀後列表 %d %s", status, body)
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatal(err)
	}
	item = nil
	for _, row := range listed {
		if row["id"] == roomID {
			item = row
		}
	}
	if item["unread"] != float64(0) {
		t.Fatalf("看過結果後 unread 應消失：%v", item)
	}
	status, body = taskDo(t, app, "GET", "/rooms/"+roomID+"/tasks", nil)
	if status != 200 {
		t.Fatalf("已讀後任務列表 %d %s", status, body)
	}
	if err := json.Unmarshal(body, &taskList); err != nil {
		t.Fatal(err)
	}
	if taskList["unread"] != float64(0) {
		t.Fatalf("看過後任務列表 unread 應消失：%v", taskList)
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
		t.Fatalf("總管與任務會話都不該出現在一般列表：%v", sessions)
	}

	nextPM, err := database.CreateSession("另一位總管", "", dir, "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	status, body = taskDo(t, app, "PUT", "/rooms/"+roomID, map[string]any{
		"members": []map[string]any{{"session_id": nextPM.ID, "role": "pm"}},
	})
	if status != 200 {
		t.Fatalf("換總管 %d %s", status, body)
	}
	status, body = taskDo(t, app, "GET", "/sessions", nil)
	if status != 200 {
		t.Fatalf("換人後 sessions %d %s", status, body)
	}
	if err := json.Unmarshal(body, &sessions); err != nil {
		t.Fatal(err)
	}
	foundOld := false
	for _, session := range sessions {
		if session["id"] == nextPM.ID {
			t.Fatalf("新總管不該出現在一般列表：%v", sessions)
		}
		if session["id"] == pmID {
			foundOld = true
			if session["name"] != "總管 · 改名後的空間" {
				t.Fatalf("換下來的自動總管應帶空間名稱：%v", session["name"])
			}
		}
	}
	if !foundOld {
		t.Fatalf("換人後舊總管應回到列表：%v", sessions)
	}

	status, _ = taskDo(t, app, "DELETE", "/rooms/"+roomID, nil)
	if status != 204 {
		t.Fatalf("刪除任務空間 %d", status)
	}
	status, body = taskDo(t, app, "GET", "/sessions", nil)
	if status != 200 {
		t.Fatalf("刪除後 sessions %d %s", status, body)
	}
	if err := json.Unmarshal(body, &sessions); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, session := range sessions {
		ids[session["id"].(string)] = true
	}
	if !ids[pmID] || !ids[nextPM.ID] {
		t.Fatalf("刪空間後兩位總管都應回到列表：%v", sessions)
	}
}

func TestDeleteRoomApprovedRenamesAutoTaskManager(t *testing.T) {
	database := testDB(t)
	rooms := NewRoomsHandler(database, nil)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Post("/rooms", rooms.Create)

	status, body := taskDo(t, app, "POST", "/rooms", map[string]any{
		"name": "MCP空間", "mode": "tasks",
		"task_defaults": map[string]any{"work_dir": t.TempDir(), "agent_type": "claude"},
	})
	if status != 201 {
		t.Fatalf("建立任務空間 %d %s", status, body)
	}
	var room map[string]any
	if err := json.Unmarshal(body, &room); err != nil {
		t.Fatal(err)
	}
	roomID := room["id"].(string)
	manager, _ := room["manager_session"].(map[string]any)
	pmID, _ := manager["id"].(string)
	if pmID == "" {
		t.Fatalf("應有總管：%v", room)
	}
	id, _, err := database.RequestOperationApproval("room_delete", roomID, pmID, roomID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ApproveOperation(id); err != nil {
		t.Fatal(err)
	}
	if err := ws.DeleteRoomApproved(database, roomID, pmID, id); err != nil {
		t.Fatal(err)
	}
	session, err := database.GetSession(pmID)
	if err != nil {
		t.Fatal(err)
	}
	if session.Name != "總管 · MCP空間" {
		t.Fatalf("MCP 刪任務空間後總管應帶空間名稱：%v", session.Name)
	}
}
