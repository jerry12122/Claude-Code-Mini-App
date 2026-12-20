package server

import (
	"fmt"
	"log/slog"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// configAccountDefs 把 config.yaml 的 agent_profiles 轉成帳號定義，並先驗證一次：
// 設定檔寫錯就讓啟動失敗，跟其他設定錯誤一樣。
func configAccountDefs(cfg *config.Config) ([]agent.AccountDef, error) {
	var out []agent.AccountDef
	seen := map[string]bool{}
	for agentType, list := range cfg.AgentProfiles {
		for _, p := range list {
			d := agent.AccountDef{Agent: agentType, Name: p.Name, Label: p.Label, Env: p.Env, Unset: p.Unset, Default: p.Default, FromConfig: true}
			if _, err := d.Resolve(""); err != nil {
				return nil, fmt.Errorf("config.yaml 的 agent_profiles.%s：%w", agentType, err)
			}
			key := agentType + "\x00" + p.Name
			if seen[key] {
				return nil, fmt.Errorf("config.yaml 的 agent_profiles.%s：帳號名稱 %s 重複", agentType, p.Name)
			}
			seen[key] = true
			out = append(out, d)
		}
	}
	return out, nil
}

// accountSource 回傳合併 config.yaml 與設定頁帳號的清單函式，注入給 ws。
func accountSource(fromConfig []agent.AccountDef, database *db.DB) func() ([]agent.AccountDef, error) {
	return func() ([]agent.AccountDef, error) {
		records, err := database.ListAgentProfiles()
		if err != nil {
			return nil, err
		}
		web := make([]agent.AccountDef, 0, len(records))
		for _, r := range records {
			web = append(web, agent.AccountDef{Agent: r.AgentType, Name: r.Name, Label: r.Label, Env: r.Env, Unset: r.Unset, Default: r.IsDefault})
		}
		return agent.MergeAccountDefs(fromConfig, web), nil
	}
}

// configAgentDirs 驗證 config.yaml 的 agent_config_dirs 並展開 ~；寫錯就讓啟動失敗。
// 資料夾不存在只記一筆警告：可能是還沒登入過，設定頁會顯示找不到。
func configAgentDirs(cfg *config.Config) (map[string]string, error) {
	out := map[string]string{}
	for agentType, raw := range cfg.AgentConfigDirs {
		if !agent.SupportsAccounts(agentType) {
			return nil, fmt.Errorf("config.yaml 的 agent_config_dirs.%s：%w", agentType, agent.ErrAccountsUnsupported)
		}
		dir, err := agent.NormalizeConfigDir(raw)
		if err != nil {
			return nil, fmt.Errorf("config.yaml 的 agent_config_dirs.%s：%w", agentType, err)
		}
		if dir == "" {
			continue
		}
		if !agent.DirExists(dir) {
			slog.Warn("[accounts] config.yaml 指定的設定目錄不存在", "agent", agentType, "dir", dir)
		}
		out[agentType] = dir
	}
	return out, nil
}
