package ws

import (
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// auto 模式下整個工具的放行規則會被 CLI 丟棄，allow_once 不得重跑（MCP respond_permission 走同一條路）。
func TestAllowOnceRejectedInAutoMode(t *testing.T) {
	database, url := startTestServer(t)
	s, err := database.CreateSession("a", "", t.TempDir(), "auto", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdatePendingDenials(s.ID, `[{"tool_name":"Bash"}]`); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(s.ID, db.SessionStatusAwaitingConfirm); err != nil {
		t.Fatal(err)
	}
	c := dialClient(t, url(s.ID))
	c.send(t, map[string]any{"type": "allow_once", "tools": []string{"Bash"}})
	// 重連的 sync 與被拒絕後的重送都要帶 no_allow，工作室頁面沒有權限模式可查。
	noAllow := func(m map[string]any) bool { return m["type"] == "permission_request" && m["no_allow"] == true }
	c.await(t, "flag on sync", noAllow)
	c.await(t, "rejection", isType("error"))
	if claimed, err := database.ClaimPendingDenials(s.ID); err != nil || !claimed {
		t.Fatalf("pending denials should stay, claimed=%v err=%v", claimed, err)
	}
}

// 擁有者可讓這一回合跳過授權重跑；會話的模式不變。訪客不行。
func TestForceRetryOwnerOnlyAndOneTurn(t *testing.T) {
	script := &compactScript{}
	useCompactScript(t, script)
	database, url := startShareServer(t)
	s, err := database.CreateSession("a", "", t.TempDir(), "auto", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdatePendingDenials(s.ID, `[{"tool_name":"Bash"}]`); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(s.ID, db.SessionStatusAwaitingConfirm); err != nil {
		t.Fatal(err)
	}
	_, ga := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "guest", time.Hour)
	guest := dialClient(t, url(s.ID, ga.Guest.Token))
	guest.send(t, map[string]any{"type": "force_retry"})
	guest.barrier(t)
	if n := len(script.prompts()); n != 0 {
		t.Fatalf("guest started %d turns", n)
	}

	owner := dialClient(t, url(s.ID, ""))
	owner.send(t, map[string]any{"type": "force_retry"})
	waitFor(t, "forced turn", func() bool { return len(script.prompts()) == 1 && !taskIsActive(s.ID) })
	script.mu.Lock()
	mode := script.opts[0].ExtraArgs[agent.ArgPermissionMode]
	script.mu.Unlock()
	if mode != "bypassPermissions" {
		t.Errorf("forced turn mode=%q", mode)
	}
	if got, _ := database.GetSession(s.ID); got.PermissionMode != "auto" {
		t.Errorf("stored mode=%q want auto", got.PermissionMode)
	}
}

type steerableScript struct{ *compactScript }

func (steerableScript) SupportsSteer() bool { return true }

// 不審查的回合只含擁有者確認的那次重跑：agent／喚醒連線不能觸發，回合中也不收插話。
func TestForceRetryRejectsAgentsAndSteer(t *testing.T) {
	script := &compactScript{}
	useCompactScript(t, script)
	agent.Register(agent.TypeClaude, func() agent.Runner { return steerableScript{script} })
	database, url := startShareServer(t, "mcp_agent", "room_wake")
	s, err := database.CreateSession("a", "", t.TempDir(), "auto", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdatePendingDenials(s.ID, `[{"tool_name":"Bash"}]`); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(s.ID, db.SessionStatusAwaitingConfirm); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"mcp_agent", "room_wake"} {
		c := dialClient(t, url(s.ID, "")+"?fixture_source="+source)
		c.send(t, map[string]any{"type": "force_retry"})
		c.barrier(t)
		if n := len(script.prompts()); n != 0 {
			t.Fatalf("%s started %d turns", source, n)
		}
	}
	owner := dialClient(t, url(s.ID, ""))
	owner.send(t, map[string]any{"type": "force_retry"})
	waitFor(t, "forced turn", func() bool { return len(script.prompts()) == 1 })
	script.mu.Lock()
	defer script.mu.Unlock()
	if script.opts[0].Steer != nil {
		t.Error("forced turn accepts steering")
	}
}

// 可編輯的訪客不能改權限模式（畫面沒有選單，伺服器也要擋），擁有者照常。
func TestGuestCannotSetMode(t *testing.T) {
	database, url := startShareServer(t)
	s, err := database.CreateSession("a", "", t.TempDir(), "auto", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	mode := func() string { x, _ := database.GetSession(s.ID); return x.PermissionMode }
	_, ga := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "guest", time.Hour)
	guest := dialClient(t, url(s.ID, ga.Guest.Token))
	guest.send(t, map[string]any{"type": "set_mode", "mode": "bypassPermissions"})
	guest.await(t, "rejection", isType("error"))
	if got := mode(); got != "auto" {
		t.Fatalf("guest changed mode to %q", got)
	}
	owner := dialClient(t, url(s.ID, ""))
	owner.send(t, map[string]any{"type": "set_mode", "mode": "default"})
	waitFor(t, "owner change", func() bool { return mode() == "default" })
}
