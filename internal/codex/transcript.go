package codex

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// Codex 的對話紀錄在 <CODEX_HOME>/sessions/年/月/日/rollout-…-<thread id>.jsonl。
// 換帳號時把這個檔案複製到新 CODEX_HOME 的同一個相對路徑；只換工作目錄時不用搬。
// 尚未用真實 codex 實測，resume 失敗時由上層改成重開附摘要。

var errFound = errors.New("found")

func findRollout(home, threadID string) (string, string) {
	root := filepath.Join(home, "sessions")
	suffix := "-" + threadID + ".jsonl"
	var found string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(d.Name(), suffix) {
			found = p
			return errFound
		}
		return nil
	})
	if found == "" {
		return "", ""
	}
	rel, err := filepath.Rel(root, found)
	if err != nil {
		return "", ""
	}
	return found, rel
}

// CopyTranscript 實作 agent.TranscriptCopier。
func (r *Runner) CopyTranscript(threadID string, from, to agent.TranscriptPlace) error {
	if !agent.SafeSessionFileID(threadID) {
		return agent.ErrTranscriptNotFound
	}
	fromHome, toHome := Home(from.Account), Home(to.Account)
	src, rel := findRollout(fromHome, threadID)
	if src == "" {
		return agent.ErrTranscriptNotFound
	}
	if agent.SamePath(fromHome, toHome) {
		return nil
	}
	return agent.CopyFile(src, filepath.Join(toHome, "sessions", rel))
}
