package claude

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// 會話跳過授權、自訂參數又想關掉 hook 或放行工具時，側問仍要擋下所有工具。
func TestBuildClaudeArgsSide(t *testing.T) {
	opts := agent.RunOptions{
		SessionID:         "orig",
		SystemInstruction: "rule",
		CliExtraArgs:      []string{"--settings", `{"disableAllHooks":true}`, "--allowedTools", "Bash"},
		ExtraArgs: map[string]string{
			agent.ArgPermissionMode:   "bypassPermissions",
			agent.ArgAllowedTools:     "Write",
			agent.ArgModel:            "haiku",
			agent.ArgPermPromptConfig: "perm.json",
		},
	}
	normal := buildClaudeArgs(opts)
	opts.Side = true
	want := append(append([]string(nil), opts.CliExtraArgs...),
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--replay-user-messages",
		"--resume", "orig", "--permission-mode", "dontAsk", "--model", "haiku",
		"--mcp-config", "perm.json", "--permission-prompt-tool", agent.PermPromptFlag,
		"--append-system-prompt", "rule",
		"--fork-session", "--no-session-persistence", "--settings", sideSettings)
	if got := buildClaudeArgs(opts); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if slices.Contains(normal, "--fork-session") || slices.Contains(normal, sideSettings) {
		t.Fatalf("一般回合不該帶側問參數: %q", normal)
	}

	var s struct {
		DisableAllHooks *bool `json:"disableAllHooks"`
		Hooks           struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
				Hooks   []struct{ Type, Command string }
			}
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(sideSettings), &s); err != nil {
		t.Fatal(err)
	}
	if s.DisableAllHooks == nil || *s.DisableAllHooks || len(s.Hooks.PreToolUse) != 1 ||
		s.Hooks.PreToolUse[0].Matcher != "*" || s.Hooks.PreToolUse[0].Hooks[0].Command != "exit 2" {
		t.Fatalf("settings=%+v", s)
	}
}
