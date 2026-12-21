package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// Agent 帳號（profile）：同一個 agent 在同一台伺服器上用不同的登入。
// 帳號＝一組要套到子程序的環境變數差異（設定、移除），目前只有 Claude 與 Codex 支援，
// 因為只有它們能用一個設定目錄（CLAUDE_CONFIG_DIR／CODEX_HOME）把登入分開。
// 見 docs/plan/todo/agent-accounts.md。

// EnvVar 是一個環境變數設定，保留順序。
type EnvVar struct {
	Key   string
	Value string
}

// Account 是解析完成、可以直接套到子程序的帳號。nil 代表沿用伺服器自己的環境。
type Account struct {
	Name  string
	Set   []EnvVar
	Unset []string
}

// AccountDef 是帳號定義（來自 config.yaml 或資料庫），值尚未展開 ~。
type AccountDef struct {
	Agent   string
	Name    string
	Label   string
	Env     map[string]string
	Unset   []string
	Default bool
	// FromConfig 為 true 表示來自 config.yaml，網頁上唯讀。
	FromConfig bool
}

// AccountSourceConfig／AccountSourceSettings 是帳號來源字串，給 API 顯示。
const (
	AccountSourceConfig   = "config"
	AccountSourceSettings = "settings"
)

var (
	accountNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	envKeyRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

// ServerAccountName 是請求裡代表「伺服器預設登入」的帳號名稱（沒套用任何帳號，用伺服器自己的環境）。
// 會話存進資料庫時一律轉成空字串；帳號名稱只能是小寫英數開頭，不會跟它撞名。
// 新建會話的空字串是「依預設帳號」，所以要明確選伺服器預設登入時得用這個名稱。
const ServerAccountName = "@server"

// ErrAccountsUnsupported 表示這個 agent 不支援多帳號。
var ErrAccountsUnsupported = errors.New("這個 agent 不支援多帳號，目前只有 Claude 與 Codex 支援")

// SupportsAccounts 回報 agentType 是否能設定多帳號。
func SupportsAccounts(agentType string) bool {
	return ConfigDirKey(agentType) != ""
}

// ConfigDirKey 回傳 agent 用來分開登入的設定目錄環境變數；不支援時為空字串。
func ConfigDirKey(agentType string) string {
	switch agentType {
	case TypeClaude:
		return "CLAUDE_CONFIG_DIR"
	case TypeCodex:
		return "CODEX_HOME"
	default:
		return ""
	}
}

// WebAllowedEnvKeys 是網頁設定頁可以設定的變數；其他變數只能寫在 config.yaml。
// 從網頁任意設 PATH、NODE_OPTIONS 之類的變數等於能在伺服器上執行任意程式，所以收成白名單。
func WebAllowedEnvKeys(agentType string) []string {
	switch agentType {
	case TypeClaude:
		return []string{"CLAUDE_CONFIG_DIR", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL"}
	case TypeCodex:
		return []string{"CODEX_HOME", "CODEX_API_KEY", "OPENAI_API_KEY", "OPENAI_BASE_URL"}
	default:
		return nil
	}
}

// IsPathEnvKey 回報 key 是否是路徑型變數（展開後必須是絕對路徑，值可以顯示給擁有者）。
func IsPathEnvKey(key string) bool {
	return key == "CLAUDE_CONFIG_DIR" || key == "CODEX_HOME"
}

// ValidAccountName 檢查帳號名稱：小寫英數、_、-，1 到 32 字。名稱會存進資料庫當代號。
func ValidAccountName(name string) bool { return accountNameRe.MatchString(name) }

// ValidEnvKey 檢查環境變數名稱。
func ValidEnvKey(key string) bool { return envKeyRe.MatchString(key) }

// ExpandHome 只展開開頭的 ~（~、~/、~\），換成 home。其他變數（$HOME、%USERPROFILE%）原樣保留。
func ExpandHome(v, home string) (string, error) {
	if !strings.HasPrefix(v, "~") {
		return v, nil
	}
	if v == "~" {
		return home, nil
	}
	if v[1] == '/' || v[1] == '\\' {
		if home == "" {
			return "", errors.New("找不到伺服器使用者的家目錄，無法展開 ~")
		}
		return filepath.Join(home, v[2:]), nil
	}
	return "", fmt.Errorf("不支援 %q 這種 ~ 寫法，只能用 ~/ 開頭", v)
}

// Resolve 驗證定義並展開 ~，得到可以套用的 Account。home 為空時用 os.UserHomeDir()。
func (d AccountDef) Resolve(home string) (*Account, error) {
	if !SupportsAccounts(d.Agent) {
		return nil, ErrAccountsUnsupported
	}
	if !ValidAccountName(d.Name) {
		return nil, fmt.Errorf("帳號名稱 %q 不合法：只能用小寫英數、_、-，1 到 32 字", d.Name)
	}
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	acc := &Account{Name: d.Name}
	keys := make([]string, 0, len(d.Env))
	for k := range d.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !ValidEnvKey(k) {
			return nil, fmt.Errorf("帳號 %s：變數名稱 %q 不合法", d.Name, k)
		}
		v, err := ExpandHome(d.Env[k], home)
		if err != nil {
			return nil, fmt.Errorf("帳號 %s 的 %s：%w", d.Name, k, err)
		}
		if IsPathEnvKey(k) && !filepath.IsAbs(v) {
			return nil, fmt.Errorf("帳號 %s 的 %s 必須是絕對路徑（可用 ~/ 開頭）", d.Name, k)
		}
		acc.Set = append(acc.Set, EnvVar{Key: k, Value: v})
	}
	for _, k := range d.Unset {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if !ValidEnvKey(k) {
			return nil, fmt.Errorf("帳號 %s：要移除的變數名稱 %q 不合法", d.Name, k)
		}
		acc.Unset = append(acc.Unset, k)
	}
	return acc, nil
}

// envKeyEqual 比對變數名稱；Windows 不分大小寫。
func envKeyEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func envKeyOf(kv string) string {
	// Windows 有 "=C:=C:\\" 這種以 = 開頭的項目，從第二個字元開始找分隔的 =。
	start := 0
	if strings.HasPrefix(kv, "=") {
		start = 1
	}
	if i := strings.Index(kv[start:], "="); i >= 0 {
		return kv[:start+i]
	}
	return kv
}

// Env 回傳套用帳號後的環境：base → 移除 Unset → 套上 Set（同名覆蓋）。a 為 nil 時回傳 base 的複本。
func (a *Account) Env(base []string) []string {
	out := make([]string, 0, len(base)+4)
	if a == nil {
		return append(out, base...)
	}
	drop := func(key string) bool {
		for _, u := range a.Unset {
			if envKeyEqual(u, key) {
				return true
			}
		}
		for _, s := range a.Set {
			if envKeyEqual(s.Key, key) {
				return true
			}
		}
		return false
	}
	for _, kv := range base {
		if drop(envKeyOf(kv)) {
			continue
		}
		out = append(out, kv)
	}
	for _, s := range a.Set {
		out = append(out, s.Key+"="+s.Value)
	}
	return out
}

// Lookup 回傳帳號套用後某個變數的值；沒設時退回 getenv（a 為 nil 時也是）。
func (a *Account) Lookup(key string, getenv func(string) string) string {
	if a != nil {
		for _, s := range a.Set {
			if envKeyEqual(s.Key, key) {
				return s.Value
			}
		}
		for _, u := range a.Unset {
			if envKeyEqual(u, key) {
				return ""
			}
		}
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	return getenv(key)
}

// AccountName 回傳帳號名稱；nil 為空字串（伺服器自己的環境）。
func (a *Account) AccountName() string {
	if a == nil {
		return ""
	}
	return a.Name
}

// MergeAccountDefs 合併 config.yaml 與資料庫的帳號：同 agent 同名時以 config.yaml 為準。
// 結果依 agent、config 在前、再依原順序排列。
func MergeAccountDefs(fromConfig, fromSettings []AccountDef) []AccountDef {
	seen := make(map[string]bool, len(fromConfig))
	out := make([]AccountDef, 0, len(fromConfig)+len(fromSettings))
	for _, d := range fromConfig {
		d.FromConfig = true
		seen[d.Agent+"\x00"+d.Name] = true
		out = append(out, d)
	}
	for _, d := range fromSettings {
		if seen[d.Agent+"\x00"+d.Name] {
			continue
		}
		d.FromConfig = false
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out
}

// DefaultAccountName 回傳某個 agent 有勾「設為預設」的帳號（多個勾選時取第一個）。
// 沒有帳號勾預設時回空字串，代表新會話用伺服器預設登入，不會自動改用列表第一個帳號。
func DefaultAccountName(defs []AccountDef, agentType string) string {
	for _, d := range defs {
		if d.Agent == agentType && d.Default {
			return d.Name
		}
	}
	return ""
}

// FindAccountDef 依 agent 與名稱找定義。
func FindAccountDef(defs []AccountDef, agentType, name string) (AccountDef, bool) {
	for _, d := range defs {
		if d.Agent == agentType && d.Name == name {
			return d, true
		}
	}
	return AccountDef{}, false
}
