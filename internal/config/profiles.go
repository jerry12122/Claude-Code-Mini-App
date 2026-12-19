package config

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// parseAgentProfiles 用 yaml.v3 直接讀 agent_profiles，保留 env 名稱的大小寫。
func parseAgentProfiles(body []byte) (map[string][]AgentProfile, error) {
	var doc struct {
		AgentProfiles map[string][]AgentProfile `yaml:"agent_profiles"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("解析 agent_profiles 失敗：%w", err)
	}
	return doc.AgentProfiles, nil
}
