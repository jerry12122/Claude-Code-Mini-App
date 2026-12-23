package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTaskToolsCreateWithoutBlocking(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/task-tools.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	defaults, marshalErr := json.Marshal(map[string]string{"agent_type": "claude", "work_dir": dir})
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, string(defaults)); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.EnsureTaskRoomManager(database, room.ID); err != nil {
		t.Fatal(err)
	}
	server := gomcp.NewServer(&gomcp.Implementation{Name: "task-tools", Version: "1"}, nil)
	registerTaskTools(server, database, "", func(*gomcp.CallToolRequest, string) (string, string, error) {
		pm, err := database.RoomPM(room.ID)
		return room.ID, pm, err
	})
	ct, st := gomcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client, err := gomcp.NewClient(&gomcp.Implementation{Name: "c", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	created, err := client.CallTool(context.Background(), &gomcp.CallToolParams{
		Name: "create_task", Arguments: map[string]any{"title": "修登入", "goal": "找出原因"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.IsError {
		msg := ""
		if len(created.Content) > 0 {
			if text, ok := created.Content[0].(*gomcp.TextContent); ok {
				msg = text.Text
			}
		}
		t.Fatalf("create_task 失敗：%s %+v", msg, created)
	}
	var out createdTaskOut
	raw, _ := json.Marshal(created.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil || out.TaskID == "" {
		t.Fatalf("應立刻回 task_id：%+v %v", created.StructuredContent, err)
	}
	listed, err := client.CallTool(context.Background(), &gomcp.CallToolParams{Name: "list_tasks"})
	if err != nil || listed.IsError {
		t.Fatalf("list_tasks：%v %+v", err, listed)
	}
	got, err := client.CallTool(context.Background(), &gomcp.CallToolParams{
		Name: "get_task", Arguments: map[string]any{"task_id": out.TaskID},
	})
	if err != nil || got.IsError {
		t.Fatalf("get_task：%v %+v", err, got)
	}
}

func TestRoomTaskToolsListed(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/task-tool-list.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	server := httptest.NewServer(NewRoomHTTPHandler(database, nil, nil))
	defer server.Close()
	client, err := gomcp.NewClient(&gomcp.Implementation{Name: "list", Version: "1"}, nil).Connect(context.Background(), &gomcp.StreamableClientTransport{Endpoint: server.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	list, err := client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, tool := range list.Tools {
		got[tool.Name] = true
	}
	for _, name := range []string{"create_task", "list_tasks", "get_task"} {
		if !got[name] {
			t.Fatalf("缺少 %s：%v", name, got)
		}
	}
	if got["ask_session"] {
		t.Fatal("任務工具不該提供阻塞的 ask_session")
	}
	for _, tool := range list.Tools {
		if tool.Name != "create_task" {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		if string(raw) != "" && (containsJSONKey(raw, "permission_mode")) {
			t.Fatalf("create_task 不該再收 permission_mode：%s", raw)
		}
	}
}

func containsJSONKey(raw []byte, key string) bool {
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return false
	}
	props, _ := schema["properties"].(map[string]any)
	_, ok := props[key]
	return ok
}
