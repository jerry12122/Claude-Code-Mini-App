package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAgentRaisesPermission(t *testing.T) {
	cases := []struct {
		agent, cur, req string
		want            bool
	}{
		{agent.TypeClaude, "default", "", false},
		{agent.TypeClaude, "default", "default", false},
		{agent.TypeClaude, "default", "acceptEdits", true},
		{agent.TypeClaude, "default", "auto", true},
		{agent.TypeClaude, "", "bypassPermissions", true},
		{agent.TypeClaude, "auto", "bypassPermissions", true},
		{agent.TypeClaude, "bypassPermissions", "auto", false},
		{agent.TypeClaude, "bypassPermissions", "bypassPermissions", false},
		{agent.TypeClaude, "default", " bypassPermissions", true},
		{agent.TypeClaude, "bypassPermissions", "made-up", true},
		{agent.TypeAntigravity, "default", "plan", false},
		{agent.TypeAntigravity, "plan", "acceptEdits", true},
		{agent.TypeAntigravity, "default", "yolo", true},
	}
	for _, c := range cases {
		if got := AgentRaisesPermission(c.agent, c.cur, c.req); got != c.want {
			t.Errorf("%s %q→%q = %v，預期 %v", c.agent, c.cur, c.req, got, c.want)
		}
	}
}

// 拿 MCP 憑證直接連 WebSocket 也不能放行或提權；使用者的連線照常。
func TestAgentConnectionCannotApproveOrRaise(t *testing.T) {
	database, dial := startShareServer(t, "mcp_agent")
	s, err := database.CreateSession("guard", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	const denials = `[{"tool_name":"Bash"}]`
	if err := database.UpdatePendingDenials(s.ID, denials); err != nil {
		t.Fatal(err)
	}
	setShellPending(s.ID, &shellPendingInfo{Command: "echo x", WorkDir: s.WorkDir})
	t.Cleanup(func() { takeShellPending(s.ID) })

	mcp := dialClient(t, dial(s.ID, "")+"?fixture_source=mcp_agent")
	mcp.await(t, "sync", isType("sync"))
	blocked := []map[string]any{
		{"type": "allow_once", "tools": []string{"Bash"}},
		{"type": "shell_run", "data": "echo y"},
		{"type": "shell_approve"},
		{"type": "shell_allow_once"},
		{"type": "shell_allow_remember_workdir"},
		{"type": "set_mode", "mode": "bypassPermissions"},
	}
	for _, m := range blocked {
		mcp.send(t, m)
	}
	mcp.barrier(t)
	if n := mcp.count(isType("error")); n != len(blocked) {
		t.Fatalf("每則都應回錯誤: %d/%d", n, len(blocked))
	}
	got, _ := database.GetSession(s.ID)
	if got.PermissionMode != "default" || got.PendingDenials != denials || peekShellPending(s.ID) == nil || taskIsActive(s.ID) || shellTaskActive(s.ID) {
		t.Fatalf("MCP 連線不應改變任何狀態: mode=%s denials=%s", got.PermissionMode, got.PendingDenials)
	}

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "sync", isType("sync"))
	owner.send(t, map[string]any{"type": "set_mode", "mode": "bypassPermissions"})
	owner.barrier(t)
	if got, _ := database.GetSession(s.ID); got.PermissionMode != "bypassPermissions" {
		t.Fatalf("使用者在畫面上選應生效: %s", got.PermissionMode)
	}
	mcp.send(t, map[string]any{"type": "set_mode", "mode": "default"})
	mcp.barrier(t)
	if got, _ := database.GetSession(s.ID); got.PermissionMode != "default" {
		t.Fatalf("調低不受影響: %s", got.PermissionMode)
	}
}
