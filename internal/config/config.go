package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/viper"
)

// ErrConfigMissing 表示工作目錄沒有 config.yaml。
// 檔案在但 YAML 壞掉或欄位非法不是這個錯誤，避免首次設定精靈把壞檔當成首次使用而覆寫。
var ErrConfigMissing = errors.New("找不到 config.yaml")

type Config struct {
	passwordFile   string
	BotToken       string  `mapstructure:"bot_token"`
	WhitelistTgIDs []int64 `mapstructure:"whitelist_tg_ids"`
	Web            Web     `mapstructure:"web"`
	NoAuth         bool    `mapstructure:"no_auth"`
	Server         Server  `mapstructure:"server"`
	DB             DB      `mapstructure:"db"`
	Shell          Shell   `mapstructure:"shell"`
	Notify         Notify  `mapstructure:"notify"`
	// McpToken 供 MCP client（其他 agent）認證 /mcp endpoint 的固定 service token；空字串表示停用 /mcp。
	McpToken string `mapstructure:"mcp_token"`
	// McpMaxHops 為 session 互問（send_message / ask_session 帶 from_session_id）的跳數上限，預設 5。
	McpMaxHops int `mapstructure:"mcp_max_hops"`
	// QuotaGuardPercent：伺服器自動啟動佇列下一則前，該 provider 任一有 percent 的額度視窗已用 ≥ 此值就暫停佇列；預設 90，0 停用。
	QuotaGuardPercent float64 `mapstructure:"quota_guard_percent"`
	// TelegramClient MTProto 個人客戶端設定（api_id 與 api_hash）
	TelegramClient TelegramClient `mapstructure:"telegram_client"`
	// AgentProfiles 是 config.yaml 的 agent_profiles：每個 agent 一串帳號。
	// 不交給 viper 解析，因為 viper 會把 env 的 key 轉成小寫（CLAUDE_CONFIG_DIR → claude_config_dir）。
	AgentProfiles map[string][]AgentProfile `mapstructure:"-"`
	// AgentConfigDirs 是 Claude、Codex 沒選帳號時讀登入與紀錄的設定目錄（agent → 路徑，可用 ~/ 開頭）。
	// 沒寫時自動找：伺服器環境的 CLAUDE_CONFIG_DIR／CODEX_HOME，再來是 ~/.claude、~/.codex。設定頁可以再覆寫。
	AgentConfigDirs map[string]string `mapstructure:"agent_config_dirs"`
	// Tasks 是任務模式排程上限。沒寫時全域 3、每種 agent 2。
	Tasks Tasks `mapstructure:"tasks"`
}

// Tasks 是任務排程上限。數字 <= 0 時改用預設：全域 3、每種 agent 2。
type Tasks struct {
	GlobalLimit   int `mapstructure:"global_limit"`
	PerAgentLimit int `mapstructure:"per_agent_limit"`
}

// AgentProfile 是 config.yaml 裡的一個 agent 帳號。驗證與 ~ 展開在 agent.AccountDef.Resolve。
type AgentProfile struct {
	Name    string            `yaml:"name"`
	Label   string            `yaml:"label"`
	Env     map[string]string `yaml:"env"`
	Unset   []string          `yaml:"unset"`
	Default bool              `yaml:"default"`
}

// Notify 任務結束時的 Telegram 推播設定。
type Notify struct {
	OnError          bool `mapstructure:"on_error"`
	OnCancel         bool `mapstructure:"on_cancel"`
	OnShellError     bool `mapstructure:"on_shell_error"`
	ErrorPreviewLen  int  `mapstructure:"error_preview_len"`
	IncludePrompt    bool `mapstructure:"include_prompt"`
	PromptPreviewLen int  `mapstructure:"prompt_preview_len"`
}

// Shell 直連 shell 執行（等同伺服器端任意指令，預設關閉）。
type Shell struct {
	Enabled         bool     `mapstructure:"enabled"`
	Timeout         string   `mapstructure:"timeout"`          // 例如 "60s"
	MaxOutputBytes  int      `mapstructure:"max_output_bytes"` // 單次輸出上限（位元組）
	AllowedCommands []string `mapstructure:"allowed_commands"` // 與工作目錄記住的指令聯集；第一個指令名稱在聯集內可免確認直接執行，其餘要擁有者確認後才執行（不是硬性禁止）
}

type Web struct {
	Password          string   `mapstructure:"password" json:"-" yaml:"-"` // 僅辨識舊設定；Load 成功後必為空。
	PasswordHash      string   `mapstructure:"password_hash" json:"-" yaml:"password_hash,omitempty"`
	AllowedCIDRs      []string `mapstructure:"allowed_cidrs"`
	TrustedProxies    []string `mapstructure:"trusted_proxies"`
	SessionTTL        string   `mapstructure:"session_ttl"`
	DefaultNotifyTgID int64    `mapstructure:"default_notify_tg_id"` // 網頁登入時預設綁定的 TG 通知對象（須在白名單）；0 表示未指定
}

type Server struct {
	Port            int `mapstructure:"port"`
	MaxMessageBytes int `mapstructure:"max_message_bytes"`
}

type DB struct {
	Path string `mapstructure:"path"`
}

// TelegramClient MTProto 個人帳號客戶端設定。
type TelegramClient struct {
	Enabled       bool   `mapstructure:"enabled"`
	APIID         int    `mapstructure:"api_id"`
	APIHash       string `mapstructure:"api_hash"`
	DefaultTarget string `mapstructure:"default_target"` // 預設聊天對象（@username 或 ID）
	SessionFile   string `mapstructure:"session_file"`   // session 儲存路徑，預設 ./telegram.session
}

func Load() (*Config, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(".")

	// 預設值
	v.SetDefault("no_auth", false)
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.max_message_bytes", 16<<20)
	v.SetDefault("db.path", "./claude-miniapp.db")
	v.SetDefault("web.session_ttl", "168h")
	v.SetDefault("web.trusted_proxies", []string{"127.0.0.1/32", "::1/128"})
	v.SetDefault("web.allowed_cidrs", []string{
		"127.0.0.0/8",
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
	})
	v.SetDefault("shell.enabled", false)
	v.SetDefault("shell.timeout", "60s")
	v.SetDefault("shell.max_output_bytes", 524288)
	v.SetDefault("notify.on_error", true)
	v.SetDefault("notify.on_cancel", false)
	v.SetDefault("notify.on_shell_error", true)
	v.SetDefault("notify.error_preview_len", 800)
	v.SetDefault("notify.include_prompt", true)
	v.SetDefault("notify.prompt_preview_len", 120)
	v.SetDefault("mcp_max_hops", 5)
	v.SetDefault("quota_guard_percent", 90)
	v.SetDefault("telegram_client.enabled", false)
	v.SetDefault("telegram_client.session_file", "./telegram.session")
	v.SetDefault("tasks.global_limit", 3)
	v.SetDefault("tasks.per_agent_limit", 2)

	if err := v.ReadInConfig(); err != nil {
		var missing viper.ConfigFileNotFoundError
		if errors.As(err, &missing) {
			return nil, fmt.Errorf("%w: %w", ErrConfigMissing, err)
		}
		return nil, errors.New("讀取 config.yaml 失敗；請檢查設定格式與存取權限")
	}

	raw, err := os.ReadFile(v.ConfigFileUsed())
	if err != nil {
		return nil, errors.New("無法讀取設定檔")
	}
	body, legacy, err := preparePasswordConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := v.ReadConfig(bytes.NewReader(body)); err != nil {
		return nil, errors.New("解析設定失敗")
	}
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, errors.New("解析設定失敗")
	}
	if cfg.AgentProfiles, err = parseAgentProfiles(body); err != nil {
		return nil, err
	}
	if cfg.Web.Password != "" || (cfg.Web.PasswordHash != "" && !passwordHashValid(cfg.Web.PasswordHash)) {
		return nil, errors.New("web 密碼設定無效；請只設定有效的 web.password_hash")
	}

	if cfg.BotToken == "" && !cfg.NoAuth {
		if cfg.Web.PasswordHash == "" {
			return nil, errors.New("需要 bot_token 或 web.password_hash")
		}
		if legacy != nil {
			if err := PasswordValid(*legacy); err != nil {
				return nil, fmt.Errorf("需要 bot_token 或 web.password_hash: %w", err)
			}
		}
	}

	if cfg.Server.MaxMessageBytes < 1 || cfg.Server.MaxMessageBytes > 256<<20 {
		return nil, errors.New("server.max_message_bytes 須介於 1 到 268435456")
	}
	if legacy != nil {
		if err := migratePasswordFile(v.ConfigFileUsed(), raw, body, replacePasswordFile); err != nil {
			return nil, err
		}
	}
	cfg.passwordFile, err = filepath.Abs(v.ConfigFileUsed())
	if err != nil {
		return nil, errors.New("無法定位密碼設定檔")
	}
	return &cfg, nil
}
