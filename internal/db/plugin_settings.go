package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
)

// settingKeyPlugins 存已啟用的外掛資料夾名稱（JSON 陣列）。不放進 GeneralSettings：那是整包覆寫。
const settingKeyPlugins = "plugins"

func enabledPlugins(q interface {
	QueryRow(string, ...any) *sql.Row
}) ([]string, error) {
	var value string
	err := q.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingKeyPlugins).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	if json.Unmarshal([]byte(value), &names) != nil {
		return nil, nil // 內容損壞時當成全部關閉
	}
	return names, nil
}

// EnabledPlugins 回傳已啟用的外掛；沒存過就是全部關閉。
func (db *DB) EnabledPlugins() (map[string]bool, error) {
	names, err := enabledPlugins(db)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out, nil
}

// SetPluginEnabled 只改一個外掛，在同一筆交易裡讀寫，同時操作不會互相蓋掉。
func (db *DB) SetPluginEnabled(name string, enabled bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	names, err := enabledPlugins(tx)
	if err != nil {
		return err
	}
	names = slices.DeleteFunc(names, func(n string) bool { return n == name })
	if enabled {
		names = append(names, name)
	}
	if names == nil {
		names = []string{}
	}
	value, err := json.Marshal(names)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingKeyPlugins, string(value)); err != nil {
		return err
	}
	return tx.Commit()
}
