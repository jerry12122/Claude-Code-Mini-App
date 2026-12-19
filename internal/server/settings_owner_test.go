package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// 帶 mcp_token 的請求不能改設定，只能讀；擁有者照常可改。
func TestSettingsWritesRejectMCPToken(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string
		owner  func(t *testing.T, base string) string
	}{
		{"web password", "mcp_token: settings-agent\nweb:\n  password: security-test-password\n", loginForSecurityTest},
		{"no_auth", "no_auth: true\nmcp_token: settings-agent\n", func(*testing.T, string) string { return "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := startTestServer(t, tc.config)
			ownerToken := tc.owner(t, base)
			request := func(method, path, body, token string) (int, map[string]any) {
				t.Helper()
				req, err := http.NewRequest(method, base+path, strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				var data map[string]any
				_ = json.NewDecoder(res.Body).Decode(&data)
				return res.StatusCode, data
			}

			general := `{"claudeAutoAllowAsk":true,"autoResumeOnQuota":true,"quotaGuardEnabled":true,"quotaGuardPercent":90,"queueDelivery":"each"}`
			for _, w := range []struct{ path, body string }{
				{"/settings/general", general},
				{"/settings/appearance", `{}`},
				{"/settings/global-instruction", `{"text":"agent 寫的","mode":"append"}`},
				{"/logs/level", `{"debug":true}`},
			} {
				if status, body := request("PUT", w.path, w.body, "settings-agent"); status != http.StatusForbidden {
					t.Fatalf("agent PUT %s = %d %v，應為 403", w.path, status, body)
				}
			}

			status, got := request("GET", "/settings/general", "", "settings-agent")
			if status != http.StatusOK {
				t.Fatalf("agent GET /settings/general = %d", status)
			}
			if got["claudeAutoAllowAsk"] == true || got["autoResumeOnQuota"] == true {
				t.Fatalf("agent 的寫入不應生效：%v", got)
			}
			if status, body := request("GET", "/logs/level", "", "settings-agent"); status != http.StatusOK || body["debug"] == true {
				t.Fatalf("agent 的日誌等級寫入不應生效：%d %v", status, body)
			}

			if status, body := request("PUT", "/settings/general", general, ownerToken); status != http.StatusOK || body["claudeAutoAllowAsk"] != true {
				t.Fatalf("擁有者 PUT /settings/general = %d %v", status, body)
			}
		})
	}
}
