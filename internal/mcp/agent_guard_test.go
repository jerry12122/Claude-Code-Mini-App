package mcp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func TestAgentToolsCannotApproveOrRaise(t *testing.T) {
	database := setupTestDB(t)
	s, err := database.CreateSession("s", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	d, ctx := &deps{db: database}, context.Background() // 沒有 Registry：必須在連線前就拒絕
	if _, _, err := d.respondPermission(ctx, nil, respondPermissionIn{SessionID: s.ID, Decision: "allow_once"}); !errors.Is(err, ws.ErrAgentApproval) {
		t.Fatalf("allow_once: %v", err)
	}
	if _, _, err := d.setPermissionMode(ctx, nil, setPermissionModeIn{SessionID: s.ID, Mode: "bypassPermissions"}); !errors.Is(err, ws.ErrAgentRaise) {
		t.Fatalf("set_permission_mode: %v", err)
	}
	for _, mode := range []string{"auto", "acceptEdits"} {
		if _, ns, err := d.createSession(ctx, nil, createSessionIn{WorkDir: t.TempDir(), PermissionMode: mode}); err != nil || ns.PermissionMode != mode {
			t.Fatalf("%s 仍有審查，AI 可以建立: %+v err=%v", mode, ns, err)
		}
	}
	for _, mode := range []string{"bypassPermissions", "made-up"} {
		if _, _, err := d.createSession(ctx, nil, createSessionIn{WorkDir: t.TempDir(), PermissionMode: mode}); !errors.Is(err, ws.ErrAgentRaise) {
			t.Fatalf("create_session %s: %v", mode, err)
		}
	}
	if _, ns, err := d.createSession(ctx, nil, createSessionIn{WorkDir: t.TempDir()}); err != nil || ns.PermissionMode != "default" {
		t.Fatalf("default 應可建立: %+v err=%v", ns, err)
	}
}

// PM 專屬憑證可以把自己有的權限分給執行者；共用的 /mcp 驗不出 PM，不行。
func TestCreateWorkerPermissionCappedToPM(t *testing.T) {
	database := setupTestDB(t)
	pm, err := database.CreateSession("PM", "", t.TempDir(), "acceptEdits", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	room, err := database.CreateRoom("r", []db.RoomMember{{SessionID: pm.ID, Role: "pm"}})
	if err != nil {
		t.Fatal(err)
	}
	create := func(h http.Handler, tool, agentType, mode string) (string, bool) {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set(PermSessionHeader, pm.ID)
			h.ServeHTTP(w, r)
		}))
		defer srv.Close()
		ctx := context.Background()
		cs, err := gomcp.NewClient(&gomcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, &gomcp.StreamableClientTransport{Endpoint: srv.URL}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		board, err := database.RoomBoard(room.ID)
		if err != nil {
			t.Fatal(err)
		}
		res, err := cs.CallTool(ctx, &gomcp.CallToolParams{Name: tool, Arguments: map[string]any{
			"expected_version": board.Version, "room_id": room.ID, "name": "w", "agent_type": agentType, "permission_mode": mode,
		}})
		if err != nil {
			t.Fatal(err)
		}
		out, _ := res.StructuredContent.(map[string]any)
		id, _ := out["session_id"].(string)
		if res.IsError || id == "" {
			text, _ := res.Content[0].(*gomcp.TextContent)
			return text.Text, false
		}
		w, err := database.GetSession(id)
		if err != nil || w.PermissionMode != out["permission_mode"] {
			t.Fatalf("回報的權限應與實際相同: %+v out=%v err=%v", w, out, err)
		}
		return w.PermissionMode, true
	}
	private := NewRoomHTTPHandler(database, nil, nil)
	shared := NewHTTPHandler(database, nil, nil, 0)
	for _, c := range []struct{ pmMode, agentType, ask, want string }{
		{"acceptEdits", agent.TypeClaude, "", "default"},
		{"acceptEdits", agent.TypeClaude, "bypassPermissions", "acceptEdits"},
		{"acceptEdits", agent.TypeClaude, "auto", "auto"},
		{"bypassPermissions", agent.TypeCursor, "bypassPermissions", "bypassPermissions"},
		{"bypassPermissions", agent.TypeCodex, "bypassPermissions", "default"},
	} {
		if err := database.UpdatePermissionMode(pm.ID, c.pmMode); err != nil {
			t.Fatal(err)
		}
		if got, ok := create(private, "create_worker", c.agentType, c.ask); !ok || got != c.want {
			t.Errorf("PM=%s %s 要求 %q → %q（%v），預期 %q", c.pmMode, c.agentType, c.ask, got, ok, c.want)
		}
	}
	if msg, ok := create(shared, "room_create_worker", agent.TypeClaude, "bypassPermissions"); ok || !strings.Contains(msg, "略過授權") {
		t.Errorf("共用憑證不應能建立跳過授權的執行者: %s", msg)
	}
	for ask, want := range map[string]string{"": "default", "auto": "auto"} {
		if got, ok := create(shared, "room_create_worker", agent.TypeClaude, ask); !ok || got != want {
			t.Errorf("共用憑證要求 %q → %s %v，預期 %s", ask, got, ok, want)
		}
	}
}
