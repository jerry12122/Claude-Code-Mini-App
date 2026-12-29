package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractFromAntigravityLines_Init(t *testing.T) {
	lines := []string{`{"type":"init","session_id":"abc","model":"gemini-3.1-pro"}`}
	info := ExtractFromAntigravityLines(lines, "")
	if !info.Ok || info.Model != "gemini-3.1-pro" {
		t.Fatalf("got %+v", info)
	}
}

func TestExtractFromCodexLines_NoStreamModelUsesFlag(t *testing.T) {
	lines := []string{`{"type":"thread.started","thread_id":"t1"}`}
	info := ExtractFromCodexLines(lines, "codex-mini-latest", nil)
	if !info.Ok || info.Model != "codex-mini-latest" || info.Source != SourceCliFlag {
		t.Fatalf("got %+v", info)
	}
}

func TestParseModelFromCliArgs(t *testing.T) {
	if got := ParseModelFromCliArgs([]string{"--verbose", "--model", "sonnet", "x"}); got != "sonnet" {
		t.Fatalf("got %q", got)
	}
	if got := ParseModelFromCliArgs([]string{"-m", "gpt-5"}); got != "gpt-5" {
		t.Fatalf("got %q", got)
	}
}

func TestReadClaudeSettingsModel(t *testing.T) {
	dir := t.TempDir()
	claudeDir := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{"model":"claude-haiku-4-5"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)

	// readClaudeSettingsModel uses UserHomeDir
	if m := readClaudeSettingsModel(nil); m != "claude-haiku-4-5" {
		t.Fatalf("got %q", m)
	}
	_ = home
}
