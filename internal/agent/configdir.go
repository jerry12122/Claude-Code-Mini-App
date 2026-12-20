package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 預設設定目錄：會話沒選帳號、或帳號沒設 CLAUDE_CONFIG_DIR／CODEX_HOME 時，Claude、Codex 存登入與對話紀錄的地方。
// 找法依序：設定頁指定 → config.yaml 的 agent_config_dirs → 伺服器啟動時就有的 CLAUDE_CONFIG_DIR／CODEX_HOME → ~/.claude、~/.codex。
// 指定的位置用 os.Setenv 套到 miniapp 自己的環境：之後啟動的 CLI 子程序（環境都從 os.Environ() 組）
// 與讀檔的地方（都經過 Account.Lookup 或 AccountConfigDir）一起換，不必每個地方各自判斷。

// 預設設定目錄的來源，給 API 顯示。
const (
	ConfigDirSourceSettings = "settings" // 設定頁指定
	ConfigDirSourceConfig   = "config"   // config.yaml 的 agent_config_dirs
	ConfigDirSourceEnv      = "env"      // 伺服器環境變數
	ConfigDirSourceHome     = "home"     // 家目錄下的預設位置
)

// ConfigDirAgents 是有設定目錄可以找的 agent。
var ConfigDirAgents = []string{TypeClaude, TypeCodex}

type envValue struct {
	value string
	set   bool
}

var defaultDirs struct {
	mu sync.Mutex
	// orig 是指定位置前的環境值（key 是環境變數名稱），取消指定時還原。
	orig map[string]envValue
	// override 是目前指定的位置與來源（key 是 agent）；沒指定時不在表內。
	override map[string]override
}

type override struct {
	dir    string
	source string
}

// homeConfigDir 是家目錄下的預設位置。
func homeConfigDir(agentType string) string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	switch agentType {
	case TypeClaude:
		return filepath.Join(home, ".claude")
	case TypeCodex:
		return filepath.Join(home, ".codex")
	}
	return ""
}

// NormalizeConfigDir 整理使用者填的設定目錄：去空白、展開開頭的 ~，必須是絕對路徑。空字串原樣回傳。
func NormalizeConfigDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", nil
	}
	home, _ := os.UserHomeDir()
	v, err := ExpandHome(dir, home)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(v) {
		return "", errors.New("設定目錄必須是絕對路徑（可用 ~/ 開頭）")
	}
	return filepath.Clean(v), nil
}

// DirExists 回報 dir 是不是存在的資料夾。
func DirExists(dir string) bool {
	if dir == "" {
		return false
	}
	st, err := os.Stat(dir)
	return err == nil && st.IsDir()
}

// DefaultConfigDir 回傳沒選帳號時 agent 實際用的設定目錄。
func DefaultConfigDir(agentType string) string {
	return AccountConfigDir(agentType, nil)
}

// AutoConfigDir 回傳沒有指定位置時會用的設定目錄與來源（env 或 home），也就是自動偵測的結果。
func AutoConfigDir(agentType string) (string, string) {
	key := ConfigDirKey(agentType)
	if key == "" {
		return "", ""
	}
	defaultDirs.mu.Lock()
	orig, saved := defaultDirs.orig[key]
	defaultDirs.mu.Unlock()
	if !saved {
		orig.value, orig.set = os.LookupEnv(key)
	}
	if v := strings.TrimSpace(orig.value); orig.set && v != "" {
		return v, ConfigDirSourceEnv
	}
	return homeConfigDir(agentType), ConfigDirSourceHome
}

// DefaultConfigDirSource 回傳目前預設設定目錄的來源。
func DefaultConfigDirSource(agentType string) string {
	defaultDirs.mu.Lock()
	o, ok := defaultDirs.override[agentType]
	defaultDirs.mu.Unlock()
	if ok {
		return o.source
	}
	_, src := AutoConfigDir(agentType)
	return src
}

// ApplyDefaultConfigDir 指定 agent 的預設設定目錄（dir 須已經過 NormalizeConfigDir）；
// dir 為空時取消指定，還原成自動偵測的結果。source 是 ConfigDirSourceSettings 或 ConfigDirSourceConfig。
func ApplyDefaultConfigDir(agentType, dir, source string) error {
	key := ConfigDirKey(agentType)
	if key == "" {
		return ErrAccountsUnsupported
	}
	defaultDirs.mu.Lock()
	defer defaultDirs.mu.Unlock()
	if defaultDirs.orig == nil {
		defaultDirs.orig = map[string]envValue{}
		defaultDirs.override = map[string]override{}
	}
	if dir == "" {
		_, had := defaultDirs.override[agentType]
		orig, saved := defaultDirs.orig[key]
		delete(defaultDirs.override, agentType)
		delete(defaultDirs.orig, key)
		if !had || !saved {
			return nil
		}
		if orig.set {
			return os.Setenv(key, orig.value)
		}
		return os.Unsetenv(key)
	}
	if _, ok := defaultDirs.orig[key]; !ok {
		v, set := os.LookupEnv(key)
		defaultDirs.orig[key] = envValue{value: v, set: set}
	}
	defaultDirs.override[agentType] = override{dir: dir, source: source}
	return os.Setenv(key, dir)
}

// ReapplyDefaultConfigDirs 在重新載入系統環境變數之後呼叫，changed 是被改到的變數名稱。
// 系統裡的新值記成自動偵測的結果，指定的位置則重新套回去，不被系統的值蓋掉。
func ReapplyDefaultConfigDirs(changed []string) error {
	defaultDirs.mu.Lock()
	defer defaultDirs.mu.Unlock()
	for _, name := range changed {
		for _, agentType := range ConfigDirAgents {
			key := ConfigDirKey(agentType)
			o, overridden := defaultDirs.override[agentType]
			if !overridden || !envKeyEqual(name, key) {
				continue
			}
			v, set := os.LookupEnv(key)
			defaultDirs.orig[key] = envValue{value: v, set: set}
			if err := os.Setenv(key, o.dir); err != nil {
				return err
			}
		}
	}
	return nil
}
