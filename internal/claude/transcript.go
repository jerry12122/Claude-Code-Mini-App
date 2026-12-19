package claude

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// Claude Code 的對話紀錄在 <設定目錄>/projects/<工作目錄轉成的資料夾名>/<session id>.jsonl，
// 同名資料夾 <session id>/ 放子 agent 與工具輸出。2026-12-19 以 2.1.353 實測：
// 換設定目錄後 --resume 找不到；把 jsonl 複製過去就能 resume。

var projectKeyRe = regexp.MustCompile(`[^a-zA-Z0-9]`)

// projectKey 是 Claude Code 用工作目錄組資料夾名的方式：非英數一律換成 -。
func projectKey(workDir string) string {
	return projectKeyRe.ReplaceAllString(workDir, "-")
}

// ConfigDir 回傳帳號實際用的 Claude 設定目錄；沒設 CLAUDE_CONFIG_DIR 時是 ~/.claude。
func ConfigDir(account *agent.Account) string {
	if dir := strings.TrimSpace(account.Lookup("CLAUDE_CONFIG_DIR", nil)); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

func findTranscript(configDir, workDir, sessionID string) string {
	name := sessionID + ".jsonl"
	if workDir != "" {
		p := filepath.Join(configDir, "projects", projectKey(workDir), name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	matches, _ := filepath.Glob(filepath.Join(configDir, "projects", "*", name))
	var best string
	var bestMod int64
	for _, m := range matches {
		if st, err := os.Stat(m); err == nil && st.Mode().IsRegular() && st.ModTime().UnixNano() > bestMod {
			best, bestMod = m, st.ModTime().UnixNano()
		}
	}
	return best
}

// CopyTranscript 實作 agent.TranscriptCopier。
func (r *Runner) CopyTranscript(sessionID string, from, to agent.TranscriptPlace) error {
	if !agent.SafeSessionFileID(sessionID) {
		return agent.ErrTranscriptNotFound
	}
	src := findTranscript(ConfigDir(from.Account), from.WorkDir, sessionID)
	if src == "" {
		return agent.ErrTranscriptNotFound
	}
	dst := filepath.Join(ConfigDir(to.Account), "projects", projectKey(to.WorkDir), sessionID+".jsonl")
	if agent.SamePath(src, dst) {
		return nil
	}
	if err := agent.CopyFile(src, dst); err != nil {
		return err
	}
	side := strings.TrimSuffix(src, ".jsonl")
	if st, err := os.Stat(side); err == nil && st.IsDir() {
		return agent.CopyTree(side, strings.TrimSuffix(dst, ".jsonl"))
	}
	return nil
}
