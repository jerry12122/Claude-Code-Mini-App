package db

import "database/sql"

// migrateTaskMode 加上任務空間欄位、任務表與會話標記。舊工作室維持 workroom。
func migrateTaskMode(tx *sql.Tx) error {
	if err := addRoomColumn(tx, "mode", "TEXT NOT NULL DEFAULT 'workroom'"); err != nil {
		return err
	}
	if err := addRoomColumn(tx, "task_defaults", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	if err := addSessionColumn(tx, "task_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	_, err := tx.Exec(`
		CREATE TABLE IF NOT EXISTS tasks (
			id               TEXT PRIMARY KEY,
			room_id          TEXT NOT NULL,
			parent_id        TEXT NOT NULL DEFAULT '',
			session_id       TEXT NOT NULL DEFAULT '',
			title            TEXT NOT NULL,
			goal             TEXT NOT NULL DEFAULT '',
			user_text        TEXT NOT NULL DEFAULT '',
			agent_type       TEXT NOT NULL DEFAULT 'claude',
			model            TEXT NOT NULL DEFAULT '',
			effort           TEXT NOT NULL DEFAULT '',
			permission_mode  TEXT NOT NULL DEFAULT 'default',
			work_dir         TEXT NOT NULL DEFAULT '',
			branch           TEXT NOT NULL DEFAULT '',
			parallel_ok      INTEGER NOT NULL DEFAULT 0,
			phase            TEXT NOT NULL DEFAULT 'queued' CHECK (phase IN ('queued', 'active', 'done', 'stopped')),
			result_text      TEXT NOT NULL DEFAULT '',
			result_at        TEXT NOT NULL DEFAULT '',
			revision         INTEGER NOT NULL DEFAULT 1,
			created_by       TEXT NOT NULL DEFAULT 'user',
			created_at       TEXT NOT NULL DEFAULT (datetime('now')),
			updated_at       TEXT NOT NULL DEFAULT (datetime('now'))
		);
		CREATE INDEX IF NOT EXISTS idx_tasks_room ON tasks (room_id, created_at, id);
		CREATE INDEX IF NOT EXISTS idx_tasks_session ON tasks (session_id);
		CREATE INDEX IF NOT EXISTS idx_tasks_phase ON tasks (phase, created_at, id);
		CREATE TABLE IF NOT EXISTS task_members (
			task_id     TEXT NOT NULL,
			session_id  TEXT NOT NULL,
			agent_type  TEXT NOT NULL DEFAULT '',
			model       TEXT NOT NULL DEFAULT '',
			joined_at   TEXT NOT NULL DEFAULT (datetime('now')),
			left_at     TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (task_id, session_id, joined_at)
		);
		CREATE INDEX IF NOT EXISTS idx_task_members_task ON task_members (task_id, joined_at);
		CREATE INDEX IF NOT EXISTS idx_sessions_task ON sessions (task_id);
	`)
	return err
}

// migrateTaskReported 記下任務結果是否已送回總管，重啟後才不會重複投遞。
// 升級當下已有結論的舊任務視為已回報，避免第一次啟動把歷史結果全部重送。
func migrateTaskReported(tx *sql.Tx) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = 'reported'`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if _, err := tx.Exec(`ALTER TABLE tasks ADD COLUMN reported INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE tasks SET reported = 1 WHERE trim(result_text) != ''`)
	return err
}

func addTaskColumn(tx *sql.Tx, name, decl string) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = ?`, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := tx.Exec(`ALTER TABLE tasks ADD COLUMN ` + name + ` ` + decl)
	return err
}

func addRoomColumn(tx *sql.Tx, name, decl string) error {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('rooms') WHERE name = ?`, name).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := tx.Exec(`ALTER TABLE rooms ADD COLUMN ` + name + ` ` + decl)
	return err
}
