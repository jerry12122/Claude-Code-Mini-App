package plugins

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writePlugin(t *testing.T, dir, name, hooks, manifest string) {
	t.Helper()
	for file, body := range map[string]string{"hooks/hooks.json": hooks, ".claude-plugin/plugin.json": manifest} {
		if body == "" {
			continue
		}
		path := filepath.Join(dir, name, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func submit(hook string) string {
	return `{"hooks":{"UserPromptSubmit":[{"hooks":[` + hook + `]}]}}`
}

func list(t *testing.T, dir string) map[string]Plugin {
	t.Helper()
	got, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Plugin{}
	for _, p := range got {
		out[p.Name] = p
	}
	return out
}

func TestListWithoutFolderIsEmpty(t *testing.T) {
	got, err := List(filepath.Join(t.TempDir(), "plugins"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

// 規格「Unsupported plugin parts are reported」的分類表。
func TestListClassifiesHooks(t *testing.T) {
	const ok = `{"type":"command","command":"python","args":["a.py"]}`
	for _, tc := range []struct {
		name, hooks, manifest string
		runnable              bool
		unsupported           string // 空字串＝不該有不支援項目
	}{
		{"supported", submit(ok), "", true, ""},
		{"shell-form", submit(`{"type":"command","command":"python a.py"}`), "", false, "args"},
		{"null-args", submit(`{"type":"command","command":"python","args":null}`), "", false, "args"},
		{"http", submit(`{"type":"http","url":"http://x"}`), "", false, "http"},
		{"mod", `{"modules":["./register.tsx"]}`, "", false, "mod"},
		{"placeholder", submit(`{"type":"command","command":"python","args":["${CLAUDE_PLUGIN_DATA}/a"]}`), "", false, "${CLAUDE_PLUGIN_DATA}"},
		{"user-config", submit(`{"type":"command","command":"${user_config.bin}","args":[]}`), "", false, "${user_config.bin}"},
		{"mixed", `{"hooks":{"UserPromptSubmit":[{"hooks":[` + ok + `]}],"PreToolUse":[{"hooks":[]}]}}`, "", true, "PreToolUse"},
		{"manifest-hooks", submit(ok), `{"name":"x","hooks":"./more.json"}`, true, "plugin.json"},
		{"broken", `{"hooks":`, "", false, "hooks.json"},
		{"wrong-shape", `{"hooks":{"UserPromptSubmit":"nope"}}`, "", false, "hooks.json"},
		{"no-wrapper", `{"UserPromptSubmit":[]}`, "", false, "hooks.json"},
		{"no-hooks-file", "", `{"name":"x"}`, false, "hooks.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writePlugin(t, dir, tc.name, tc.hooks, tc.manifest)
			writePlugin(t, dir, "neighbour", submit(ok), "")
			got := list(t, dir)
			p, found := got[tc.name]
			if !found || (len(p.Hooks) > 0) != tc.runnable {
				t.Fatalf("found=%v plugin=%+v，可執行應為 %v", found, p, tc.runnable)
			}
			joined := strings.Join(p.Unsupported, "\n")
			if (tc.unsupported == "") != (joined == "") || !strings.Contains(joined, tc.unsupported) {
				t.Fatalf("unsupported=%q，應含 %q", joined, tc.unsupported)
			}
			if len(got["neighbour"].Hooks) != 1 {
				t.Fatalf("旁邊正常的外掛受影響: %+v", got["neighbour"])
			}
		})
	}
}

func TestListReadsManifestAndIgnoresBadNames(t *testing.T) {
	dir := t.TempDir()
	hooks := submit(`{"type":"command","command":"python","args":[]}`)
	writePlugin(t, dir, "coach", hooks, "\ufeff"+`{"name":"coach","description":"英文建議"}`)
	for _, bad := range []string{".git", "Has Space", "UPPER", strings.Repeat("a", 65)} {
		writePlugin(t, dir, bad, hooks, "")
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := list(t, dir)
	if len(got) != 1 || got["coach"].Description != "英文建議" || got["coach"].Root != filepath.Join(dir, "coach") {
		t.Fatalf("got=%+v", got)
	}
}

func TestListTimeoutDefaultAndCap(t *testing.T) {
	for raw, want := range map[string]time.Duration{
		"": 30 * time.Second, `,"timeout":0`: 30 * time.Second, `,"timeout":-5`: 30 * time.Second,
		`,"timeout":1`: time.Second, `,"timeout":1e300`: 120 * time.Second,
	} {
		dir := t.TempDir()
		writePlugin(t, dir, "p", submit(`{"type":"command","command":"python","args":[]`+raw+`}`), "")
		if hooks := list(t, dir)["p"].Hooks; len(hooks) != 1 || hooks[0].Timeout != want {
			t.Errorf("%q: hooks=%+v，應為 %v", raw, hooks, want)
		}
	}
}
