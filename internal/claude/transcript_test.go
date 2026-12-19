package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestCopyTranscriptToOtherAccountAndDir(t *testing.T) {
	root := t.TempDir()
	cfgA, cfgB := filepath.Join(root, "a"), filepath.Join(root, "b")
	oldDir, newDir := filepath.Join(root, "proj"), filepath.Join(root, "proj-v2")
	sid := "11111111-2222-4333-8444-555555555555"
	src := filepath.Join(cfgA, "projects", projectKey(oldDir), sid+".jsonl")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(src), sid, "subagents"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(src, []byte(`{"type":"user"}`+"\n"), 0o600)
	os.WriteFile(filepath.Join(filepath.Dir(src), sid, "subagents", "x.jsonl"), []byte("{}\n"), 0o600)

	from := agent.TranscriptPlace{Account: &agent.Account{Name: "a", Set: []agent.EnvVar{{Key: "CLAUDE_CONFIG_DIR", Value: cfgA}}}, WorkDir: oldDir}
	to := agent.TranscriptPlace{Account: &agent.Account{Name: "b", Set: []agent.EnvVar{{Key: "CLAUDE_CONFIG_DIR", Value: cfgB}}}, WorkDir: newDir}
	if err := (&Runner{}).CopyTranscript(sid, from, to); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(cfgB, "projects", projectKey(newDir), sid+".jsonl")
	if b, err := os.ReadFile(dst); err != nil || string(b) != `{"type":"user"}`+"\n" {
		t.Fatalf("目的地沒有紀錄：%v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dst), sid, "subagents", "x.jsonl")); err != nil {
		t.Fatalf("子 agent 紀錄沒帶過去：%v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("原處的紀錄應該留著")
	}
	if err := (&Runner{}).CopyTranscript("22222222-2222-4333-8444-555555555555", from, to); err != agent.ErrTranscriptNotFound {
		t.Fatalf("找不到應回 ErrTranscriptNotFound：%v", err)
	}
	if err := (&Runner{}).CopyTranscript("../x", from, to); err != agent.ErrTranscriptNotFound {
		t.Fatal("不安全的 id 要拒絕")
	}
}
