package agent

import (
	"os"
	"path/filepath"
	"runtime"
)

// AccountConfigDir 回傳帳號實際用的設定目錄；沒設時是 ~/.claude 或 ~/.codex。
func AccountConfigDir(agentType string, acc *Account) string {
	if key := ConfigDirKey(agentType); key != "" {
		if dir := acc.Lookup(key, nil); dir != "" {
			return dir
		}
	}
	home, _ := os.UserHomeDir()
	switch agentType {
	case TypeClaude:
		return filepath.Join(home, ".claude")
	case TypeCodex:
		return filepath.Join(home, ".codex")
	}
	return ""
}

// Login 狀態：只看本機檔案與 API key，不啟動 CLI。
const (
	LoginYes     = "yes"
	LoginNo      = "no"
	LoginUnknown = "unknown"
)

// AccountLoginStatus 判斷帳號有沒有登入。macOS 的 Claude 登入在鑰匙圈，看不到檔案時回 unknown。
func AccountLoginStatus(agentType string, acc *Account) string {
	dir := AccountConfigDir(agentType, acc)
	switch agentType {
	case TypeClaude:
		if acc.Lookup("ANTHROPIC_API_KEY", nil) != "" || acc.Lookup("ANTHROPIC_AUTH_TOKEN", nil) != "" {
			return LoginYes
		}
		if _, err := os.Stat(filepath.Join(dir, ".credentials.json")); err == nil {
			return LoginYes
		}
		if runtime.GOOS == "darwin" {
			return LoginUnknown
		}
		return LoginNo
	case TypeCodex:
		if acc.Lookup("CODEX_API_KEY", nil) != "" {
			return LoginYes
		}
		if _, err := os.Stat(filepath.Join(dir, "auth.json")); err == nil {
			return LoginYes
		}
		return LoginNo
	}
	return LoginUnknown
}
