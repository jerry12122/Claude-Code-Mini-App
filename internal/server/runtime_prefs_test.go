package server

import (
	"net/http"
	"testing"
)

// 通知、預設通知對象、登入有效期在設定頁改了就生效；沒改過的沿用 config。
func TestRuntimePrefsOverrideConfig(t *testing.T) {
	base := startTestServer(t, "whitelist_tg_ids: [123, 456]\nnotify:\n  on_cancel: true\n  error_preview_len: 300\nweb:\n  password: security-test-password\n  session_ttl: 48h\n")
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)

	status, got := m.do("GET", "/settings/runtime", "", owner)
	notify, _ := got["notify"].(map[string]any)
	if status != 200 || got["notifyFromConfig"] != true || notify["onCancel"] != true || notify["errorPreviewLen"] != float64(300) ||
		got["sessionTtlHours"] != float64(48) || got["defaultNotifyTgId"] != float64(0) || len(got["users"].([]any)) != 2 {
		t.Fatalf("初始值應沿用 config：%d %v", status, got)
	}

	body := `{"notify":{"onError":false,"onCancel":false,"onShellError":true,"errorPreviewLen":2000,"includePrompt":false,"promptPreviewLen":120}}`
	status, got = m.do("PUT", "/settings/runtime", body, owner)
	notify, _ = got["notify"].(map[string]any)
	if status != 200 || got["notifyFromConfig"] != false || notify["onError"] != false || notify["errorPreviewLen"] != float64(2000) || got["sessionTtlHours"] != float64(48) {
		t.Fatalf("改通知：%d %v", status, got)
	}
	if status, _ := m.do("PUT", "/settings/runtime", `{"notify":{"errorPreviewLen":5,"promptPreviewLen":120}}`, owner); status != 400 {
		t.Fatalf("錯誤長度 5 應為 400，得 %d", status)
	}
	if status, _ := m.do("PUT", "/settings/runtime", `{"defaultNotifyTgId":999}`, owner); status != 400 {
		t.Fatalf("不在白名單的通知對象應為 400，得 %d", status)
	}
	if status, got := m.do("PUT", "/settings/runtime", `{"defaultNotifyTgId":456,"sessionTtlHours":720}`, owner); status != 200 || got["defaultNotifyTgId"] != float64(456) || got["sessionTtlHours"] != float64(720) {
		t.Fatalf("改通知對象與有效期：%d %v", status, got)
	}
	if status, _ := m.do("PUT", "/settings/runtime", `{"sessionTtlHours":0}`, owner); status != 400 {
		t.Fatalf("有效期 0 應為 400，得 %d", status)
	}

	t.Cleanup(func() { m.do("PUT", "/logs/level", `{"debug":false}`, owner) })
	if status, got := m.do("PUT", "/logs/level", `{"debug":true}`, owner); status != 200 || got["debug"] != true {
		t.Fatalf("開 Debug：%d %v", status, got)
	}
	if _, got := m.do("GET", "/settings/runtime", "", owner); got["debugLog"] != true {
		t.Fatalf("Debug 應已開啟並存起來：%v", got)
	}
	if status, _ := m.do("PUT", "/settings/runtime", body, ""); status != http.StatusUnauthorized {
		t.Fatalf("未登入改設定應為 401，得 %d", status)
	}
}
