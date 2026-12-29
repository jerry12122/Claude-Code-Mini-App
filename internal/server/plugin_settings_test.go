package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestPluginSettings(t *testing.T) {
	base := startTestServer(t, "mcp_token: agent-token\nweb:\n  password: security-test-password\n")
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)

	status, got := m.do("GET", "/settings/plugins", "", owner)
	if list, ok := got["plugins"].([]any); status != 200 || !ok || len(list) != 0 {
		t.Fatalf("沒有資料夾 = %d %v，應為空清單", status, got)
	}

	// 伺服器啟動後才放外掛，不必重啟就看得到。
	for name, hooks := range map[string]string{
		"coach": `{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"python","args":["a.py"]}]}]}}`,
		"mod":   `{"modules":["./register.tsx"]}`,
	} {
		dir := filepath.Join("plugins", name, "hooks")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "hooks.json"), []byte(hooks), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plugin := func(name string) map[string]any {
		t.Helper()
		status, got := m.do("GET", "/settings/plugins", "", owner)
		if dir, _ := got["dir"].(string); status != 200 || !filepath.IsAbs(dir) {
			t.Fatalf("GET = %d %v", status, got)
		}
		for _, p := range got["plugins"].([]any) {
			if p := p.(map[string]any); p["name"] == name {
				return p
			}
		}
		t.Fatalf("清單缺少 %s: %v", name, got)
		return nil
	}
	if p := plugin("coach"); p["enabled"] != false || p["runnable"] != true || len(p["unsupported"].([]any)) != 0 {
		t.Fatalf("coach=%v，應可執行且預設關閉", p)
	}
	if p := plugin("mod"); p["runnable"] != false || len(p["unsupported"].([]any)) != 1 {
		t.Fatalf("mod=%v，應不可執行並列出原因", p)
	}

	// 可輸入的訪客也不能看或改外掛。
	_, sess := m.do("POST", "/sessions", `{"name":"shared","work_dir":"."}`, owner)
	id, _ := sess["id"].(string)
	status, share := m.do("POST", "/sessions/"+id+"/shares", `{"role":"editor","mode":"live"}`, owner)
	joined, _ := json.Marshal(map[string]any{"pin": share["pin"], "nickname": "guest"})
	_, guest := m.do("POST", fmt.Sprintf("/share/%v/join", share["token"]), string(joined), "")
	guestToken, _ := guest["guest_token"].(string)
	if guestToken == "" {
		t.Fatalf("加入分享失敗: %d %v %v", status, share, guest)
	}
	// 主題：不必開啟外掛就列得出來，寫壞的附原因；訪客與 agent 不能讀。
	themes := filepath.Join("plugins", "coach", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"a.json": `{"name":"甲","dark":{"background":"#000000","surface":"#111111","text":"#ffffff","accent":"#ff8800"}}`,
		"b.json": `{`,
	} {
		if err := os.WriteFile(filepath.Join(themes, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	status, got = m.do("GET", "/settings/themes", "", owner)
	found, _ := got["themes"].([]any)
	if status != 200 || len(found) != 2 {
		t.Fatalf("主題 = %d %v", status, got)
	}
	if a, b := found[0].(map[string]any), found[1].(map[string]any); a["id"] != "coach/a" || a["css"] == "" || a["error"] != nil || b["error"] == nil {
		t.Fatalf("主題 = %v", found)
	}
	if status, _ := m.do("GET", "/settings/themes?share="+guestToken, "", ""); status != 403 {
		t.Errorf("訪客讀主題 = %d，應為 403", status)
	}
	if status, _ := m.do("GET", "/settings/themes", "", "agent-token"); status != 403 {
		t.Errorf("agent 讀主題 = %d，應為 403", status)
	}
	if err := os.RemoveAll(themes); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "PUT"} {
		path := "/settings/plugins"
		if method == "PUT" {
			path += "/coach"
		}
		if status, got := m.do(method, path+"?share="+guestToken, `{"enabled":true}`, ""); status != 403 {
			t.Errorf("訪客 %s = %d %v，應為 403", method, status, got)
		}
	}

	for _, tc := range []struct {
		name, path, body, token string
		want                    int
	}{
		{"未登入讀取", "", "", "", 401},
		{"未登入寫入", "/coach", `{"enabled":true}`, "", 401},
		{"agent 讀取", "", "", "agent-token", 403},
		{"agent 寫入", "/coach", `{"enabled":true}`, "agent-token", 403},
		{"不存在", "/nope", `{"enabled":true}`, owner, 404},
		{"跳脫路徑", "/..%2Fcoach", `{"enabled":true}`, owner, 404},
		{"不可執行", "/mod", `{"enabled":true}`, owner, 400},
		{"缺欄位", "/coach", `{}`, owner, 400},
		{"型別錯", "/coach", `{"enabled":"true"}`, owner, 400},
	} {
		method := "PUT"
		if tc.path == "" {
			method = "GET"
		}
		if status, got := m.do(method, "/settings/plugins"+tc.path, tc.body, tc.token); status != tc.want {
			t.Errorf("%s = %d %v，應為 %d", tc.name, status, got, tc.want)
		}
	}
	if plugin("coach")["enabled"] != false {
		t.Fatal("被拒絕的請求改動了啟用狀態")
	}
	for _, on := range []string{"true", "false"} {
		if status, got := m.do("PUT", "/settings/plugins/coach", `{"enabled":`+on+`}`, owner); status != 200 {
			t.Fatalf("PUT %s = %d %v", on, status, got)
		}
		if plugin("coach")["enabled"] != (on == "true") {
			t.Fatalf("PUT %s 後狀態不符", on)
		}
	}
}
