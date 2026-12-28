package ws

import (
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// 可編輯的訪客也不能碰 Shell：畫面沒有開關，伺服器要擋，否則可直接在主機上執行任意指令。
func TestEditorGuestCannotUseShell(t *testing.T) {
	database, url := startShareServer(t)
	// bypassPermissions 下 shell_run 不需確認，最能看出有沒有擋住。
	s, err := database.CreateSession("a", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	_, ga := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "guest", time.Hour)
	guest := dialClient(t, url(s.ID, ga.Guest.Token))
	attacks := []map[string]any{
		{"type": "set_input_mode", "mode": "shell"},
		{"type": "shell_run", "data": "echo hi"},
		{"type": "shell_exec", "data": "echo hi"},
		{"type": "shell_approve"},
		{"type": "shell_cancel"},
		{"type": "shell_allow_once"},
		{"type": "shell_allow_remember_workdir"},
		{"type": "shell_deny"},
	}
	for _, a := range attacks {
		guest.send(t, a)
	}
	guest.barrier(t)
	if got := guest.count(isType("error")); got != len(attacks) {
		t.Errorf("errors=%d want %d", got, len(attacks))
	}
	if x, _ := database.GetSession(s.ID); x.InputMode != "agent" {
		t.Errorf("input mode=%q", x.InputMode)
	}
	if n := len(userMessages(database, s.ID)); n != 0 || shellTaskActive(s.ID) {
		t.Errorf("guest ran shell: messages=%d active=%v", n, shellTaskActive(s.ID))
	}
}
