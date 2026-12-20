package db

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// SettingKeyAgentConfigDirs 存設定頁指定的 Claude、Codex 預設設定目錄（agent → 絕對路徑）。
// 沒有的 agent 沿用 config.yaml 的 agent_config_dirs 或自動偵測。
const SettingKeyAgentConfigDirs = "agent_config_dirs"

// GetAgentConfigDirs 讀取設定頁指定的預設設定目錄；沒有設定列或內容損壞時回空。
func (db *DB) GetAgentConfigDirs() (map[string]string, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, SettingKeyAgentConfigDirs).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if json.Unmarshal([]byte(value), &out) != nil || out == nil {
		return map[string]string{}, nil
	}
	return out, nil
}

// SetAgentConfigDir 指定某個 agent 的預設設定目錄；dir 為空時取消指定。
func (db *DB) SetAgentConfigDir(agentType, dir string) error {
	dirs, err := db.GetAgentConfigDirs()
	if err != nil {
		return err
	}
	if dir == "" {
		delete(dirs, agentType)
	} else {
		dirs[agentType] = dir
	}
	encoded, err := json.Marshal(dirs)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, SettingKeyAgentConfigDirs, string(encoded))
	return err
}
