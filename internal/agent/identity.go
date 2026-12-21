package agent

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// AccountIdentity 是從本機登入檔讀到的帳號資訊，只給擁有者在設定頁、新建會話看「這是哪個帳號」。
// 不啟動 CLI、不連網；讀不到的欄位留空。不含任何 token。
type AccountIdentity struct {
	// Email 是登入的帳號 email（Claude 的 oauthAccount、Codex 的 id_token）。
	Email string `json:"email,omitempty"`
	// Plan 是訂閱方案（Claude 的 subscriptionType、Codex 的 chatgpt_plan_type），原樣小寫。
	Plan string `json:"plan,omitempty"`
	// Org 是 Claude 的組織名稱。
	Org string `json:"org,omitempty"`
	// Method 是登入方式：oauth（訂閱登入）或 api_key；看不出來時為空。
	Method string `json:"method,omitempty"`
}

// 登入方式。
const (
	AuthMethodOAuth  = "oauth"
	AuthMethodAPIKey = "api_key"
)

// identityFileLimit 是登入檔讀取上限；.claude.json 會累積專案紀錄，但遠小於這個值。
const identityFileLimit = 32 << 20

// ReadAccountIdentity 讀帳號的登入資訊。acc 為 nil 時讀伺服器預設登入。
func ReadAccountIdentity(agentType string, acc *Account) AccountIdentity {
	dir := AccountConfigDir(agentType, acc)
	switch agentType {
	case TypeClaude:
		return readClaudeIdentity(dir, acc)
	case TypeCodex:
		return readCodexIdentity(dir, acc)
	}
	return AccountIdentity{}
}

func readClaudeIdentity(dir string, acc *Account) AccountIdentity {
	// 設了 API key 時 claude 優先用它，訂閱登入的 email 不是實際在用的帳號。
	if acc.Lookup("ANTHROPIC_API_KEY", nil) != "" || acc.Lookup("ANTHROPIC_AUTH_TOKEN", nil) != "" {
		return AccountIdentity{Method: AuthMethodAPIKey}
	}
	var id AccountIdentity
	for _, p := range claudeProfilePaths(dir, acc) {
		var cfg struct {
			OAuthAccount *struct {
				EmailAddress     string `json:"emailAddress"`
				OrganizationName string `json:"organizationName"`
			} `json:"oauthAccount"`
		}
		if readJSONFile(p, &cfg) && cfg.OAuthAccount != nil && strings.TrimSpace(cfg.OAuthAccount.EmailAddress) != "" {
			id.Email = strings.TrimSpace(cfg.OAuthAccount.EmailAddress)
			id.Org = strings.TrimSpace(cfg.OAuthAccount.OrganizationName)
			break
		}
	}
	var cred struct {
		ClaudeAiOauth *struct {
			AccessToken      string `json:"accessToken"`
			SubscriptionType string `json:"subscriptionType"`
		} `json:"claudeAiOauth"`
	}
	if dir != "" && readJSONFile(filepath.Join(dir, ".credentials.json"), &cred) && cred.ClaudeAiOauth != nil {
		id.Plan = strings.ToLower(strings.TrimSpace(cred.ClaudeAiOauth.SubscriptionType))
		if cred.ClaudeAiOauth.AccessToken != "" {
			id.Method = AuthMethodOAuth
		}
	}
	if id.Method == "" && id.Email != "" {
		id.Method = AuthMethodOAuth
	}
	return id
}

// claudeProfilePaths 列出 Claude 存使用者設定（含 oauthAccount）的檔案：設了 CLAUDE_CONFIG_DIR 時在
// <dir>/.claude.json，否則在家目錄的 .claude.json；舊版放在 <dir>/.config.json。
func claudeProfilePaths(dir string, acc *Account) []string {
	var out []string
	if strings.TrimSpace(acc.Lookup("CLAUDE_CONFIG_DIR", nil)) != "" && dir != "" {
		out = append(out, filepath.Join(dir, ".claude.json"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, filepath.Join(home, ".claude.json"))
	}
	if dir != "" {
		out = append(out, filepath.Join(dir, ".config.json"))
	}
	return out
}

func readCodexIdentity(dir string, acc *Account) AccountIdentity {
	if acc.Lookup("CODEX_API_KEY", nil) != "" {
		return AccountIdentity{Method: AuthMethodAPIKey}
	}
	if dir == "" {
		return AccountIdentity{}
	}
	var auth struct {
		APIKey *string `json:"OPENAI_API_KEY"`
		Tokens *struct {
			IDToken string `json:"id_token"`
		} `json:"tokens"`
	}
	if !readJSONFile(filepath.Join(dir, "auth.json"), &auth) {
		return AccountIdentity{}
	}
	if auth.Tokens != nil && auth.Tokens.IDToken != "" {
		id := AccountIdentity{Method: AuthMethodOAuth}
		var claims struct {
			Email string `json:"email"`
			Auth  struct {
				PlanType string `json:"chatgpt_plan_type"`
			} `json:"https://api.openai.com/auth"`
		}
		if jwtClaims(auth.Tokens.IDToken, &claims) {
			id.Email = strings.TrimSpace(claims.Email)
			id.Plan = strings.ToLower(strings.TrimSpace(claims.Auth.PlanType))
		}
		return id
	}
	if auth.APIKey != nil && strings.TrimSpace(*auth.APIKey) != "" {
		return AccountIdentity{Method: AuthMethodAPIKey}
	}
	return AccountIdentity{}
}

// jwtClaims 只解出 JWT 的 payload，不驗簽：這裡只拿來顯示，不拿來授權。
func jwtClaims(token string, out any) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

func readJSONFile(path string, out any) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() || st.Size() > identityFileLimit {
		return false
	}
	return json.NewDecoder(f).Decode(out) == nil
}
