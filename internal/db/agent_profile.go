package db

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// AgentProfile 是設定頁建立的 agent 帳號。Env 可能含 API key，不得直接序列化給前端。
type AgentProfile struct {
	AgentType string            `json:"-"`
	Name      string            `json:"-"`
	Label     string            `json:"-"`
	Env       map[string]string `json:"-"`
	Unset     []string          `json:"-"`
	IsDefault bool              `json:"-"`
	Position  int               `json:"-"`
}

// ErrAgentProfileInUse 表示還有會話在用這個帳號，不能刪除。
var ErrAgentProfileInUse = errors.New("還有會話在用這個帳號")

func migrateAgentProfiles(tx *sql.Tx) error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS agent_profiles (
		agent_type TEXT NOT NULL,
		name       TEXT NOT NULL,
		label      TEXT NOT NULL DEFAULT '',
		env        TEXT NOT NULL DEFAULT '{}',
		unset_env  TEXT NOT NULL DEFAULT '[]',
		is_default INTEGER NOT NULL DEFAULT 0,
		position   INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT (datetime('now')),
		updated_at TEXT NOT NULL DEFAULT (datetime('now')),
		PRIMARY KEY (agent_type, name)
	)`); err != nil {
		return err
	}
	// agent_profile：會話用的帳號名稱；空字串＝伺服器自己的環境（升級前建立的會話都是這樣）。
	return addSessionColumn(tx, "agent_profile", "TEXT NOT NULL DEFAULT ''")
}

// ListAgentProfiles 依 agent、位置列出設定頁的帳號。
func (db *DB) ListAgentProfiles() ([]AgentProfile, error) {
	rows, err := db.Query(`SELECT agent_type, name, label, env, unset_env, is_default, position FROM agent_profiles ORDER BY agent_type, position, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgentProfile
	for rows.Next() {
		var p AgentProfile
		var envJSON, unsetJSON string
		if err := rows.Scan(&p.AgentType, &p.Name, &p.Label, &envJSON, &unsetJSON, &p.IsDefault, &p.Position); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(envJSON), &p.Env); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(unsetJSON), &p.Unset); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SaveAgentProfile 新增或整筆更新一個帳號。IsDefault 為 true 時同 agent 其他帳號的預設會取消。
func (db *DB) SaveAgentProfile(p AgentProfile) error {
	if p.Env == nil {
		p.Env = map[string]string{}
	}
	if p.Unset == nil {
		p.Unset = []string{}
	}
	envJSON, err := json.Marshal(p.Env)
	if err != nil {
		return err
	}
	unsetJSON, err := json.Marshal(p.Unset)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if p.IsDefault {
		if _, err := tx.Exec(`UPDATE agent_profiles SET is_default = 0 WHERE agent_type = ? AND name != ?`, p.AgentType, p.Name); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO agent_profiles (agent_type, name, label, env, unset_env, is_default, position)
		VALUES (?, ?, ?, ?, ?, ?, COALESCE((SELECT MAX(position) + 1 FROM agent_profiles WHERE agent_type = ?), 0))
		ON CONFLICT(agent_type, name) DO UPDATE SET label = excluded.label, env = excluded.env, unset_env = excluded.unset_env,
			is_default = excluded.is_default, updated_at = datetime('now')`,
		p.AgentType, p.Name, p.Label, string(envJSON), string(unsetJSON), p.IsDefault, p.AgentType); err != nil {
		return err
	}
	return tx.Commit()
}

// CountSessionsUsingProfile 回傳用這個帳號的會話數。
func (db *DB) CountSessionsUsingProfile(agentType, name string) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE agent_type = ? AND agent_profile = ?`, agentType, name).Scan(&n)
	return n, err
}

// DeleteAgentProfile 刪除帳號；還有會話在用時回傳 ErrAgentProfileInUse。
func (db *DB) DeleteAgentProfile(agentType, name string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sessions WHERE agent_type = ? AND agent_profile = ?`, agentType, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrAgentProfileInUse
	}
	if _, err := tx.Exec(`DELETE FROM agent_profiles WHERE agent_type = ? AND name = ?`, agentType, name); err != nil {
		return err
	}
	return tx.Commit()
}
