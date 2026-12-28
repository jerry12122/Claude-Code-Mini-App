package db

import "database/sql"

const settingKeyWhatsNewSeen = "whats_new_seen"

// WhatsNewSeen 回傳擁有者看過版本重點的最後版本；沒有紀錄時為空字串。
func (db *DB) WhatsNewSeen() (string, error) {
	var v string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingKeyWhatsNewSeen).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (db *DB) SetWhatsNewSeen(version string) error {
	_, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		settingKeyWhatsNewSeen, version)
	return err
}

// HasSessions 用來分辨全新安裝與升級。
func (db *DB) HasSessions() (bool, error) {
	var has bool
	err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sessions)`).Scan(&has)
	return has, err
}
