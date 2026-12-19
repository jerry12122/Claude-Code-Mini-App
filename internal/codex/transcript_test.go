package codex

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestCopyRolloutToOtherHome(t *testing.T) {
	root := t.TempDir()
	homeA, homeB := filepath.Join(root, "a"), filepath.Join(root, "b")
	id := "0199aaaa-bbbb-7ccc-8ddd-eeeeeeeeeeee"
	rel := filepath.Join("2026", "12", "19", "rollout-2026-12-19T10-00-00-"+id+".jsonl")
	src := filepath.Join(homeA, "sessions", rel)
	os.MkdirAll(filepath.Dir(src), 0o700)
	os.WriteFile(src, []byte("{}\n"), 0o600)
	acc := func(h string) *agent.Account {
		return &agent.Account{Name: "x", Set: []agent.EnvVar{{Key: "CODEX_HOME", Value: h}}}
	}
	if err := (&Runner{}).CopyTranscript(id, agent.TranscriptPlace{Account: acc(homeA)}, agent.TranscriptPlace{Account: acc(homeB)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(homeB, "sessions", rel)); err != nil {
		t.Fatalf("沒有複製到新 CODEX_HOME：%v", err)
	}
	if err := (&Runner{}).CopyTranscript("missing", agent.TranscriptPlace{Account: acc(homeA)}, agent.TranscriptPlace{Account: acc(homeB)}); err != agent.ErrTranscriptNotFound {
		t.Fatalf("got %v", err)
	}
}
