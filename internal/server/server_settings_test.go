package server

import (
	"runtime"
	"testing"
)

// 伺服器分頁只讀顯示 config；agent 看不到，非 Windows 不能重新載入環境變數。
func TestServerSettingsReadOnly(t *testing.T) {
	base := startTestServer(t, "mcp_token: server-agent\nshell:\n  enabled: true\n  allowed_commands: [git, ls]\nweb:\n  password: security-test-password\n")
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)

	status, got := m.do("GET", "/settings/server", "", owner)
	shell, _ := got["shell"].(map[string]any)
	if status != 200 || got["noAuth"] != false || got["botConfigured"] != false || got["yourIp"] != "127.0.0.1" ||
		shell["enabled"] != true || len(shell["allowedCommands"].([]any)) != 2 || len(got["allowedCidrs"].([]any)) == 0 {
		t.Fatalf("伺服器設定 = %d %v", status, got)
	}
	for _, r := range []struct{ method, path string }{{"GET", "/settings/server"}, {"GET", "/settings/server/cli"}, {"POST", "/settings/server/reload-env"}} {
		if status, _ := m.do(r.method, r.path, "", "server-agent"); status != 403 {
			t.Fatalf("agent %s %s = %d，應為 403", r.method, r.path, status)
		}
	}
	status, got = m.do("GET", "/settings/server/cli", "", owner)
	if tools, _ := got["tools"].([]any); status != 200 || len(tools) != 5 {
		t.Fatalf("CLI 偵測 = %d %v", status, got)
	}
	if runtime.GOOS != "windows" {
		if status, got := m.do("POST", "/settings/server/reload-env", "", owner); status != 409 || got["code"] != "unsupported" {
			t.Fatalf("非 Windows 重新載入 = %d %v", status, got)
		}
	}
}
