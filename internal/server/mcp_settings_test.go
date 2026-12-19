package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type mcpTestClient struct {
	t    *testing.T
	base string
}

func (m mcpTestClient) do(method, path, body, token string) (int, map[string]any) {
	m.t.Helper()
	req, err := http.NewRequest(method, m.base+path, strings.NewReader(body))
	if err != nil {
		m.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer res.Body.Close()
	var data map[string]any
	_ = json.NewDecoder(res.Body).Decode(&data)
	return res.StatusCode, data
}

const mcpInitialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`

// 從設定頁開啟 MCP、產生與撤銷 token，全部不必重啟就生效。
func TestMCPSettingsRuntimeToggleAndTokens(t *testing.T) {
	base := startTestServer(t, "web:\n  password: security-test-password\n")
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)

	if status, _ := m.do("POST", "/mcp", mcpInitialize, owner); status != http.StatusNotFound {
		t.Fatalf("關閉時 /mcp = %d，應為 404", status)
	}
	status, got := m.do("GET", "/settings/mcp", "", owner)
	if status != 200 || got["enabled"] != false || got["maxHops"] != float64(5) || got["passwordAvailable"] != true {
		t.Fatalf("初始設定 = %d %v", status, got)
	}

	if status, _ := m.do("PUT", "/settings/mcp", `{"enabled":true}`, owner); status != 400 {
		t.Fatalf("開啟不附密碼 = %d，應為 400", status)
	}
	if status, got := m.do("PUT", "/settings/mcp", `{"enabled":true,"password":"wrong-password"}`, owner); status != 403 {
		t.Fatalf("開啟附錯密碼 = %d，應為 403 %v", status, got)
	}
	if status, got := m.do("PUT", "/settings/mcp", `{"enabled":true,"password":"security-test-password"}`, owner); status != 200 || got["enabled"] != true {
		t.Fatalf("開啟 = %d %v", status, got)
	}
	if status, _ := m.do("POST", "/settings/mcp/tokens", `{"name":"EVE"}`, owner); status != 400 {
		t.Fatalf("產生 token 不附密碼 = %d，應為 400", status)
	}
	status, created := m.do("POST", "/settings/mcp/tokens", `{"name":"EVE","password":"security-test-password"}`, owner)
	secret, _ := created["secret"].(string)
	if status != 201 || !strings.HasPrefix(secret, "mcp_") {
		t.Fatalf("產生 token = %d %v", status, created)
	}
	tokenID := created["token"].(map[string]any)["id"].(string)

	if status, _ := m.do("POST", "/mcp", mcpInitialize, secret); status != 200 {
		t.Fatalf("用新 token 連 /mcp = %d", status)
	}
	if status, _ := m.do("GET", "/sessions", "", secret); status != 200 {
		t.Fatalf("用新 token 讀會話 = %d", status)
	}
	// agent 不能讀寫自己的權限設定。
	for _, r := range []struct{ method, path, body string }{
		{"GET", "/settings/mcp", ""},
		{"PUT", "/settings/mcp", `{"maxHops":9}`},
		{"POST", "/settings/mcp/tokens", `{"name":"x","password":"security-test-password"}`},
		{"DELETE", "/settings/mcp/tokens/" + tokenID, ""},
	} {
		if status, _ := m.do(r.method, r.path, r.body, secret); status != 403 {
			t.Fatalf("agent %s %s = %d，應為 403", r.method, r.path, status)
		}
	}

	status, got = m.do("GET", "/settings/mcp", "", owner)
	tokens, _ := got["tokens"].([]any)
	if status != 200 || len(tokens) != 1 {
		t.Fatalf("token 清單 = %d %v", status, got)
	}
	listed := tokens[0].(map[string]any)
	if listed["name"] != "EVE" || listed["last4"] != secret[len(secret)-4:] || listed["lastUsedAt"] == nil || listed["source"] != "web" {
		t.Fatalf("清單內容 = %v", listed)
	}
	if strings.Contains(string(mustJSON(t, got)), secret) {
		t.Fatal("清單不應含完整 token")
	}

	if status, _ := m.do("PUT", "/settings/mcp", `{"maxHops":0}`, owner); status != 400 {
		t.Fatalf("跳數 0 = %d，應為 400", status)
	}
	if status, got := m.do("PUT", "/settings/mcp", `{"maxHops":8}`, owner); status != 200 || got["maxHops"] != float64(8) {
		t.Fatalf("跳數 8 = %d %v", status, got)
	}

	// 關閉：token 立即失效，/mcp 回 404；關閉不必密碼。
	if status, _ := m.do("PUT", "/settings/mcp", `{"enabled":false}`, owner); status != 200 {
		t.Fatalf("關閉 = %d", status)
	}
	if status, _ := m.do("GET", "/sessions", "", secret); status != 401 {
		t.Fatalf("關閉後 token 讀會話 = %d，應為 401", status)
	}
	if status, _ := m.do("POST", "/mcp", mcpInitialize, secret); status != 404 {
		t.Fatalf("關閉後 /mcp = %d，應為 404", status)
	}

	// 重新開啟後撤銷：token 立即失效。
	m.do("PUT", "/settings/mcp", `{"enabled":true,"password":"security-test-password"}`, owner)
	if status, _ := m.do("GET", "/sessions", "", secret); status != 200 {
		t.Fatalf("重開後 token = %d", status)
	}
	if status, _ := m.do("DELETE", "/settings/mcp/tokens/"+tokenID, "", owner); status != 204 {
		t.Fatalf("撤銷 = %d", status)
	}
	if status, _ := m.do("GET", "/sessions", "", secret); status != 401 {
		t.Fatalf("撤銷後 token = %d，應為 401", status)
	}
}

// config.yaml 的 mcp_token 照舊有效，網頁唯讀、不能關服務。
func TestMCPSettingsConfigTokenIsForced(t *testing.T) {
	base := startTestServer(t, "mcp_token: config-agent-token\nmcp_max_hops: 3\nweb:\n  password: security-test-password\n")
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)

	status, got := m.do("GET", "/settings/mcp", "", owner)
	tokens, _ := got["tokens"].([]any)
	if status != 200 || got["enabled"] != true || got["forcedByConfig"] != true || got["maxHops"] != float64(3) || len(tokens) != 1 {
		t.Fatalf("config token 設定 = %d %v", status, got)
	}
	if first := tokens[0].(map[string]any); first["source"] != "config" || first["last4"] != "oken" {
		t.Fatalf("config token 列 = %v", first)
	}
	if strings.Contains(string(mustJSON(t, got)), "config-agent-token") {
		t.Fatal("不應回傳 config 的完整 token")
	}
	if status, _ := m.do("PUT", "/settings/mcp", `{"enabled":false}`, owner); status != 409 {
		t.Fatalf("關閉 config 強制的服務 = %d，應為 409", status)
	}
	if status, _ := m.do("DELETE", "/settings/mcp/tokens/config", "", owner); status != 409 {
		t.Fatalf("撤銷 config token = %d，應為 409", status)
	}
	if status, _ := m.do("POST", "/mcp", mcpInitialize, "config-agent-token"); status != 200 {
		t.Fatalf("config token 連 /mcp = %d", status)
	}
	if status, got := m.do("PUT", "/settings/mcp", `{"maxHops":7}`, owner); status != 200 || got["maxHops"] != float64(7) || got["enabled"] != true {
		t.Fatalf("改跳數 = %d %v", status, got)
	}
}
