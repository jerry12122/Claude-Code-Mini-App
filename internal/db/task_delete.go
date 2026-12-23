package db

// DeleteTask 刪掉任務、成員紀錄與任務會話（含訊息、佇列、分享）。
// 接續自它的任務會清掉 parent_id；工作資料夾裡的檔案不動。
func (db *DB) DeleteTask(id string) error {
	task, err := db.GetTask(id)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE tasks SET parent_id = '', revision = revision + 1, updated_at = datetime('now') WHERE parent_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM task_members WHERE task_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM tasks WHERE id = ?`, id); err != nil {
		return err
	}
	if task.SessionID != "" {
		if err := deleteSessionRows(tx, task.SessionID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
