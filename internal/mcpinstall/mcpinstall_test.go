package mcpinstall

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

const (
	testURL   = "http://127.0.0.1:8080/mcp"
	testToken = "mcp_SECRET"
)

func testEnv(t *testing.T, vars map[string]string) Env {
	t.Helper()
	return Env{Home: t.TempDir(), Getenv: func(k string) string { return vars[k] }}
}

func mustTarget(t *testing.T, a string, env Env) Target {
	t.Helper()
	tg, err := TargetFor(a, env)
	if err != nil {
		t.Fatal(err)
	}
	return tg
}

func TestTargetsDefaultPaths(t *testing.T) {
	env := testEnv(t, nil)
	got, err := Targets(env)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		agent.TypeClaude:      filepath.Join(env.Home, ".claude.json"),
		agent.TypeCodex:       filepath.Join(env.Home, ".codex", "config.toml"),
		agent.TypeCursor:      filepath.Join(env.Home, ".cursor", "mcp.json"),
		agent.TypeKiroACP:     filepath.Join(env.Home, ".kiro", "settings", "mcp.json"),
		agent.TypeAntigravity: filepath.Join(env.Home, ".gemini", "config", "mcp_config.json"),
	}
	if len(got) != len(want) {
		t.Fatalf("got %d targets", len(got))
	}
	for _, tg := range got {
		if tg.Path != want[tg.Agent] {
			t.Errorf("%s: path %q, want %q", tg.Agent, tg.Path, want[tg.Agent])
		}
	}
}

func TestTargetsHonorConfigDirEnv(t *testing.T) {
	dir := t.TempDir()
	env := testEnv(t, map[string]string{"CLAUDE_CONFIG_DIR": filepath.Join(dir, "c"), "CODEX_HOME": "~/codex-work", "unused": ""})
	if got := mustTarget(t, agent.TypeClaude, env).Path; got != filepath.Join(dir, "c", ".claude.json") {
		t.Errorf("claude path %q", got)
	}
	if got := mustTarget(t, agent.TypeCodex, env).Path; got != filepath.Join(env.Home, "codex-work", "config.toml") {
		t.Errorf("codex path %q", got)
	}
	// 相對路徑不可靠，退回預設位置。
	env2 := testEnv(t, map[string]string{"CODEX_HOME": "relative/dir"})
	if got := mustTarget(t, agent.TypeCodex, env2).Path; got != filepath.Join(env2.Home, ".codex", "config.toml") {
		t.Errorf("relative CODEX_HOME path %q", got)
	}
}

func TestTargetForUnknown(t *testing.T) {
	if _, err := TargetFor("telegram", testEnv(t, nil)); err == nil {
		t.Fatal("want error")
	}
	if Known("telegram") || !Known(agent.TypeCodex) {
		t.Fatal("Known wrong")
	}
}

func TestInstallClaudeKeepsOtherKeysAndOrder(t *testing.T) {
	env := testEnv(t, nil)
	tg := mustTarget(t, agent.TypeClaude, env)
	orig := `{"zeta":1,"mcpServers":{"other":{"command":"x"}},"alpha":{"b":2,"a":"<&>"}}`
	if err := os.WriteFile(tg.Path, []byte(orig), 0o640); err != nil {
		t.Fatal(err)
	}
	replaced, err := Install(tg, testURL, testToken)
	if err != nil || replaced {
		t.Fatalf("replaced=%v err=%v", replaced, err)
	}
	data, _ := os.ReadFile(tg.Path)
	s := string(data)
	if !(strings.Index(s, `"zeta"`) < strings.Index(s, `"mcpServers"`) && strings.Index(s, `"mcpServers"`) < strings.Index(s, `"alpha"`)) {
		t.Errorf("top-level order changed:\n%s", s)
	}
	if strings.Index(s, `"b"`) > strings.Index(s, `"a"`) || !strings.Contains(s, `"<&>"`) {
		t.Errorf("nested value changed:\n%s", s)
	}
	var parsed struct {
		McpServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	m := parsed.McpServers["miniapp"]
	if m["type"] != "http" || m["url"] != testURL || m["headers"].(map[string]any)["Authorization"] != "Bearer "+testToken {
		t.Errorf("entry = %v", m)
	}
	if _, ok := parsed.McpServers["other"]; !ok {
		t.Error("other server lost")
	}
	if bak, _ := os.ReadFile(tg.Path + ".miniapp-bak"); string(bak) != orig {
		t.Errorf("backup = %q", bak)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(tg.Path); st.Mode().Perm() != 0o640 {
			t.Errorf("perm = %v", st.Mode().Perm())
		}
	}
	ok, err := Installed(tg)
	if err != nil || !ok {
		t.Fatalf("Installed = %v %v", ok, err)
	}
	// 再裝一次是取代。
	replaced, err = Install(tg, testURL, "mcp_NEW")
	if err != nil || !replaced {
		t.Fatalf("second install replaced=%v err=%v", replaced, err)
	}
	data, _ = os.ReadFile(tg.Path)
	if strings.Contains(string(data), testToken) || !strings.Contains(string(data), "mcp_NEW") {
		t.Errorf("token not replaced:\n%s", data)
	}
}

func TestInstallCreatesMissingFile(t *testing.T) {
	env := testEnv(t, nil)
	for _, a := range []string{agent.TypeCursor, agent.TypeKiroACP, agent.TypeAntigravity} {
		tg := mustTarget(t, a, env)
		if ok, err := Installed(tg); ok || err != nil {
			t.Fatalf("%s Installed before = %v %v", a, ok, err)
		}
		if _, err := Install(tg, testURL, testToken); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
		data, err := os.ReadFile(tg.Path)
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct {
			McpServers map[string]map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatal(err)
		}
		key := "url"
		if a == agent.TypeAntigravity {
			key = "serverUrl"
		}
		if parsed.McpServers["miniapp"][key] != testURL {
			t.Errorf("%s entry = %v", a, parsed.McpServers["miniapp"])
		}
		if _, err := os.Stat(tg.Path + ".miniapp-bak"); err == nil {
			t.Errorf("%s: backup made for new file", a)
		}
		if runtime.GOOS != "windows" {
			if st, _ := os.Stat(tg.Path); st.Mode().Perm() != 0o600 {
				t.Errorf("%s perm = %v", a, st.Mode().Perm())
			}
		}
	}
}

func TestInstallRejectsBrokenJSON(t *testing.T) {
	env := testEnv(t, nil)
	tg := mustTarget(t, agent.TypeCursor, env)
	os.MkdirAll(filepath.Dir(tg.Path), 0o700)
	for _, bad := range []string{`{"mcpServers": `, `[1,2]`, `{"mcpServers": []}`, `{} {}`} {
		os.WriteFile(tg.Path, []byte(bad), 0o600)
		if _, err := Install(tg, testURL, testToken); err == nil {
			t.Errorf("%q: want error", bad)
		}
		if data, _ := os.ReadFile(tg.Path); string(data) != bad {
			t.Errorf("%q: file changed to %q", bad, data)
		}
	}
	// null 的 mcpServers 視為空。
	os.WriteFile(tg.Path, []byte(`{"mcpServers": null}`), 0o600)
	if _, err := Install(tg, testURL, testToken); err != nil {
		t.Fatal(err)
	}
}

func TestInstallCodexAppendsAndReplaces(t *testing.T) {
	env := testEnv(t, nil)
	tg := mustTarget(t, agent.TypeCodex, env)
	os.MkdirAll(filepath.Dir(tg.Path), 0o700)
	orig := strings.Join([]string{
		`# 我的設定`,
		`model = "gpt-5"`,
		``,
		`[mcp_servers.miniapp]`,
		`url = "http://old/mcp"`,
		`bearer_token_env_var = "MINIAPP_MCP_TOKEN"`,
		``,
		`[mcp_servers.miniapp.env]`,
		`A = "1"`,
		``,
		`[mcp_servers.other] # 註解`,
		`command = "x"`,
		``,
	}, "\r\n")
	os.WriteFile(tg.Path, []byte(orig), 0o600)
	replaced, err := Install(tg, testURL, testToken)
	if err != nil || !replaced {
		t.Fatalf("replaced=%v err=%v", replaced, err)
	}
	data, _ := os.ReadFile(tg.Path)
	s := string(data)
	if !strings.Contains(s, "# 我的設定") || !strings.Contains(s, "[mcp_servers.other] # 註解") {
		t.Errorf("comments lost:\n%s", s)
	}
	if strings.Contains(s, "http://old/mcp") || strings.Contains(s, "MINIAPP_MCP_TOKEN") || strings.Contains(s, `A = "1"`) {
		t.Errorf("old entry not removed:\n%s", s)
	}
	if strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\n") {
		t.Errorf("mixed line endings:\n%q", s)
	}
	var m map[string]any
	if err := toml.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	e := m["mcp_servers"].(map[string]any)["miniapp"].(map[string]any)
	if e["url"] != testURL || e["http_headers"].(map[string]any)["Authorization"] != "Bearer "+testToken {
		t.Errorf("entry = %v", e)
	}
	if m["model"] != "gpt-5" {
		t.Error("model lost")
	}
	if ok, err := Installed(tg); !ok || err != nil {
		t.Fatalf("Installed = %v %v", ok, err)
	}
}

func TestInstallCodexNewFileAndBadInput(t *testing.T) {
	env := testEnv(t, nil)
	tg := mustTarget(t, agent.TypeCodex, env)
	replaced, err := Install(tg, testURL, testToken)
	if err != nil || replaced {
		t.Fatalf("replaced=%v err=%v", replaced, err)
	}
	data, _ := os.ReadFile(tg.Path)
	if !strings.HasPrefix(string(data), "[mcp_servers.miniapp]\n") {
		t.Errorf("new file:\n%s", data)
	}
	// 無效的 TOML 與無法自動取代的寫法都不動原檔。
	for _, bad := range []string{"model = ", "[mcp_servers]\nminiapp.url = \"x\"\n"} {
		os.WriteFile(tg.Path, []byte(bad), 0o600)
		if _, err := Install(tg, testURL, testToken); err == nil {
			t.Errorf("%q: want error", bad)
		}
		if got, _ := os.ReadFile(tg.Path); string(got) != bad {
			t.Errorf("%q: file changed", bad)
		}
	}
}

func TestInstallRequiresURLAndToken(t *testing.T) {
	tg := mustTarget(t, agent.TypeCursor, testEnv(t, nil))
	if _, err := Install(tg, "", testToken); err == nil {
		t.Fatal("want error")
	}
	if _, err := Install(tg, testURL, ""); err == nil {
		t.Fatal("want error")
	}
}
