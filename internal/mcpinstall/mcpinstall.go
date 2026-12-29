// Package mcpinstall 把 miniapp 的 MCP 連線寫進這台電腦上各 agent 的全域設定檔。
//
// 只處理「預設位置」：Claude 與 Codex 會尊重伺服器環境裡的 CLAUDE_CONFIG_DIR／CODEX_HOME，
// 其餘 agent 用家目錄下的固定路徑。設定檔裡其他內容原樣保留，只新增或取代名為 miniapp 的那一筆。
package mcpinstall

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// ServerName 是寫進各 agent 設定檔的 MCP server 名稱，與設定頁的連線範例一致。
const ServerName = "miniapp"

// 設定檔格式。
const (
	formatClaude    = "claude-json" // mcpServers.<name> = {type:"http", url, headers}
	formatURLJSON   = "url-json"    // mcpServers.<name> = {url, headers}（Cursor、Kiro）
	formatServerURL = "serverurl"   // mcpServers.<name> = {serverUrl, headers}（Antigravity）
	formatCodexTOML = "codex-toml"  // [mcp_servers.<name>] url、http_headers
)

// Target 是一個可以安裝的 agent 與它的設定檔位置。
type Target struct {
	Agent  string `json:"agent"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	format string
}

// Env 讓測試替換環境變數與家目錄。
type Env struct {
	Getenv func(string) string
	Home   string
}

func (e Env) getenv(k string) string {
	if e.Getenv == nil {
		return os.Getenv(k)
	}
	return e.Getenv(k)
}

func (e Env) home() (string, error) {
	if e.Home != "" {
		return e.Home, nil
	}
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return "", errors.New("找不到伺服器使用者的家目錄")
	}
	return h, nil
}

// Agents 是精靈會列出的 agent，順序與 CLI 檢查相同。
var Agents = []string{agent.TypeClaude, agent.TypeCodex, agent.TypeCursor, agent.TypeKiroACP, agent.TypeAntigravity}

// Targets 回傳每個 agent 的預設設定檔位置。找不到家目錄時回傳錯誤。
func Targets(env Env) ([]Target, error) {
	out := make([]Target, 0, len(Agents))
	for _, a := range Agents {
		t, err := TargetFor(a, env)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// TargetFor 回傳單一 agent 的預設設定檔位置。
func TargetFor(agentType string, env Env) (Target, error) {
	home, err := env.home()
	if err != nil {
		return Target{}, err
	}
	dirFromEnv := func(key, fallback string) string {
		if v := strings.TrimSpace(env.getenv(key)); v != "" {
			if exp, err := agent.ExpandHome(v, home); err == nil && filepath.IsAbs(exp) {
				return exp
			}
		}
		return fallback
	}
	switch agentType {
	case agent.TypeClaude:
		// 設了 CLAUDE_CONFIG_DIR 時，Claude 的使用者設定在 <dir>/.claude.json；否則在家目錄。
		dir := dirFromEnv("CLAUDE_CONFIG_DIR", home)
		return Target{Agent: agentType, Label: "Claude Code", Path: filepath.Join(dir, ".claude.json"), format: formatClaude}, nil
	case agent.TypeCodex:
		dir := dirFromEnv("CODEX_HOME", filepath.Join(home, ".codex"))
		return Target{Agent: agentType, Label: "Codex", Path: filepath.Join(dir, "config.toml"), format: formatCodexTOML}, nil
	case agent.TypeCursor:
		return Target{Agent: agentType, Label: "Grok Build", Path: filepath.Join(home, ".cursor", "mcp.json"), format: formatURLJSON}, nil
	case agent.TypeKiroACP:
		return Target{Agent: agentType, Label: "Kiro", Path: filepath.Join(home, ".kiro", "settings", "mcp.json"), format: formatURLJSON}, nil
	case agent.TypeAntigravity:
		return Target{Agent: agentType, Label: "Antigravity", Path: filepath.Join(home, ".gemini", "config", "mcp_config.json"), format: formatServerURL}, nil
	default:
		return Target{}, fmt.Errorf("不支援的 agent：%q", agentType)
	}
}

// Known 回報 agentType 是否可以安裝。
func Known(agentType string) bool {
	for _, a := range Agents {
		if a == agentType {
			return true
		}
	}
	return false
}

// Installed 回報設定檔裡是否已經有 miniapp 這筆。檔案不存在時為 false。
func Installed(t Target) (bool, error) {
	data, err := os.ReadFile(t.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if t.format == formatCodexTOML {
		return codexHasServer(data, ServerName)
	}
	return jsonHasServer(data, ServerName)
}

// Install 把 miniapp 寫進 t 的設定檔。replaced 表示原本已有同名的一筆、這次取代掉。
// 原檔不能解析時不動它並回傳錯誤。改寫前會把原檔留一份 <檔名>.miniapp-bak。
func Install(t Target, url, token string) (replaced bool, err error) {
	if url == "" || token == "" {
		return false, errors.New("缺少網址或 token")
	}
	orig, err := os.ReadFile(t.Path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	var next []byte
	switch t.format {
	case formatCodexTOML:
		next, replaced, err = codexUpsert(orig, ServerName, url, token)
	case formatClaude, formatURLJSON, formatServerURL:
		next, replaced, err = jsonUpsert(orig, ServerName, jsonEntry(t.format, url, token))
	default:
		return false, fmt.Errorf("不支援的格式：%q", t.format)
	}
	if err != nil {
		return false, err
	}
	perm := fs.FileMode(0o600)
	if exists {
		if st, err := os.Stat(t.Path); err == nil {
			perm = st.Mode().Perm()
		}
		if err := os.WriteFile(t.Path+".miniapp-bak", orig, perm); err != nil {
			return false, fmt.Errorf("無法備份原設定檔：%w", err)
		}
	} else if err := os.MkdirAll(filepath.Dir(t.Path), 0o700); err != nil {
		return false, err
	}
	return replaced, writeAtomic(t.Path, next, perm)
}

// writeAtomic 先寫同目錄的暫存檔再改名，agent 不會讀到寫一半的檔案。
func writeAtomic(path string, data []byte, perm fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func(e error) error {
		f.Close()
		os.Remove(tmp)
		return e
	}
	if _, err := f.Write(data); err != nil {
		return cleanup(err)
	}
	if err := f.Sync(); err != nil {
		return cleanup(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
