package server

import (
	"fmt"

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
