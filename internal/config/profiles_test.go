package config

import "testing"

func TestParseAgentProfilesKeepsEnvCase(t *testing.T) {
	body := []byte(`
agent_profiles:
  claude:
    - name: personal
    - name: work
      label: 公司
      env:
        CLAUDE_CONFIG_DIR: ~/.claude-work
      unset: [ANTHROPIC_API_KEY]
  codex:
    - name: work
      default: true
      env:
        CODEX_HOME: ~/.codex-work
`)
	got, err := parseAgentProfiles(body)
	if err != nil {
		t.Fatal(err)
	}
	claude := got["claude"]
	if len(claude) != 2 || claude[0].Name != "personal" || claude[1].Label != "公司" {
		t.Fatalf("claude = %+v", claude)
	}
	if claude[1].Env["CLAUDE_CONFIG_DIR"] != "~/.claude-work" {
		t.Fatalf("env key 大小寫沒保留：%+v", claude[1].Env)
	}
	if len(claude[1].Unset) != 1 || claude[1].Unset[0] != "ANTHROPIC_API_KEY" {
		t.Fatalf("unset = %v", claude[1].Unset)
	}
	if !got["codex"][0].Default || got["codex"][0].Env["CODEX_HOME"] != "~/.codex-work" {
		t.Fatalf("codex = %+v", got["codex"])
	}
}

func TestParseAgentProfilesMissing(t *testing.T) {
	got, err := parseAgentProfiles([]byte("server:\n  port: 8080\n"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v err %v", got, err)
	}
}
