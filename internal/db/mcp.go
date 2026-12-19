package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// SettingKeyMCP 是設定頁「MCP」分頁的開關與互問跳數上限；token 另存 mcp_tokens 表。
const SettingKeyMCP = "mcp"

// MCPMaxHopsMin、MCPMaxHopsMax 是設定頁可填的互問跳數範圍。
const (
	MCPMaxHopsMin = 1
	MCPMaxHopsMax = 20
)

var ErrMCPMaxHops = errors.New("maxHops 須介於 1 到 20")

// MCPSettings 是存在資料庫的 MCP 設定。Enabled 只代表網頁開關；config.yaml 有 mcp_token 時服務一律開著。
type MCPSettings struct {
	Enabled bool `json:"enabled"`
	MaxHops int  `json:"maxHops"`
}

// Validate 檢查使用者送來的值。
func (s MCPSettings) Validate() error {
	if s.MaxHops < MCPMaxHopsMin || s.MaxHops > MCPMaxHopsMax {
		return ErrMCPMaxHops
	}
	return nil
}

// GetMCPSettings 讀取 MCP 設定；stored=false 表示設定頁還沒存過（呼叫端用 config 值當初始值）。
func (db *DB) GetMCPSettings() (s MCPSettings, stored bool, err error) {
	var value string
	err = db.QueryRow(`SELECT value FROM settings WHERE key = ?`, SettingKeyMCP).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return MCPSettings{}, false, nil
	}
	if err != nil {
		return MCPSettings{}, false, err
	}
	if json.Unmarshal([]byte(value), &s) != nil {
		// 設定損壞時保持關閉，跳數交給呼叫端的預設。
		return MCPSettings{}, false, nil
	}
	return s, true, nil
}

// PutMCPSettings 整包覆寫 MCP 設定。
func (db *DB) PutMCPSettings(s MCPSettings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, SettingKeyMCP, string(encoded))
	return err
}

// MCPToken 是設定頁產生的一把 MCP token。只存 SHA-256 雜湊，完整 token 只在產生當下回傳一次。
type MCPToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Last4      string     `json:"last4"`
	Hash       string     `json:"-"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	LastUsedIP string     `json:"lastUsedIp,omitempty"`
}

func migrateMCPTokens(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS mcp_tokens (
		id           TEXT PRIMARY KEY,
		name         TEXT NOT NULL,
		token_hash   TEXT NOT NULL UNIQUE,
		last4        TEXT NOT NULL,
		created_at   INTEGER NOT NULL,
		last_used_at INTEGER NOT NULL DEFAULT 0,
		last_used_ip TEXT NOT NULL DEFAULT ''
	)`)
	return err
}

// CreateMCPToken 新增一把 token。
func (db *DB) CreateMCPToken(t MCPToken) error {
	_, err := db.Exec(`INSERT INTO mcp_tokens (id, name, token_hash, last4, created_at) VALUES (?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.Hash, t.Last4, t.CreatedAt.UnixMilli())
	return err
}

// ListMCPTokens 依建立時間列出所有 token（含雜湊，供伺服器比對；JSON 不輸出雜湊）。
func (db *DB) ListMCPTokens() ([]MCPToken, error) {
	rows, err := db.Query(`SELECT id, name, token_hash, last4, created_at, last_used_at, last_used_ip FROM mcp_tokens ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPToken{}
	for rows.Next() {
		var t MCPToken
		var created, used int64
		if err := rows.Scan(&t.ID, &t.Name, &t.Hash, &t.Last4, &created, &used, &t.LastUsedIP); err != nil {
			return nil, err
		}
		t.CreatedAt = time.UnixMilli(created).UTC()
		if used > 0 {
			u := time.UnixMilli(used).UTC()
			t.LastUsedAt = &u
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteMCPToken 撤銷一把 token；不存在時回傳 false。
func (db *DB) DeleteMCPToken(id string) (bool, error) {
	res, err := db.Exec(`DELETE FROM mcp_tokens WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// TouchMCPToken 記錄最後使用時間與來源 IP。
func (db *DB) TouchMCPToken(id string, at time.Time, ip string) error {
	_, err := db.Exec(`UPDATE mcp_tokens SET last_used_at = ?, last_used_ip = ? WHERE id = ?`, at.UnixMilli(), ip, id)
	return err
}
