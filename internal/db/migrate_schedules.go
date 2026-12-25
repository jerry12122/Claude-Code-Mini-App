package db

import "database/sql"

func migrateSchedules(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS schedules (
		id               INTEGER PRIMARY KEY AUTOINCREMENT,
		session_id       TEXT NOT NULL,
		prompt           TEXT NOT NULL,
		kind             TEXT NOT NULL,
		run_at           TEXT NOT NULL DEFAULT '',
		time_of_day      TEXT NOT NULL DEFAULT '',
		weekdays         TEXT NOT NULL DEFAULT '',
		interval_minutes INTEGER NOT NULL DEFAULT 0,
		fresh_context    INTEGER NOT NULL DEFAULT 0,
		enabled          INTEGER NOT NULL DEFAULT 1,
		next_run_at      TEXT NOT NULL DEFAULT '',
		pending_since    TEXT NOT NULL DEFAULT '',
		last_run_at      TEXT NOT NULL DEFAULT '',
		last_result      TEXT NOT NULL DEFAULT '',
		fail_count       INTEGER NOT NULL DEFAULT 0,
		created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
	)`)
	return err
}
