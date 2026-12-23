package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ErrTaskReportStale 表示交付當下結論已被改寫，這批回報應留待下次重送。
var ErrTaskReportStale = errors.New("任務結論已更新，稍後再送回報")

// TaskReportStamp 用來確認標記已回報時，結論仍是交出的那一版。
type TaskReportStamp struct {
	ID       string
	Revision int
	ResultAt string
}

// DeliverTaskReports 把合併回報排進總管佇列，並在同一筆交易標記已回報。
// 任一筆 revision 或 result_at 對不上就整批回滾，避免舊結論被標成已送、新結論從此消失。
func (db *DB) DeliverTaskReports(pmID, roomID, content string, stamps []TaskReportStamp) error {
	if strings.TrimSpace(pmID) == "" || strings.TrimSpace(roomID) == "" || strings.TrimSpace(content) == "" || len(stamps) == 0 {
		return errors.New("回報資料不完整")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stamp := range stamps {
		var revision, reported int
		var resultAt, resultText string
		err := tx.QueryRow(`SELECT revision, result_at, result_text, reported FROM tasks WHERE id = ? AND room_id = ?`, stamp.ID, roomID).
			Scan(&revision, &resultAt, &resultText, &reported)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		if reported != 0 || revision != stamp.Revision || resultAt != stamp.ResultAt || strings.TrimSpace(resultText) == "" {
			return ErrTaskReportStale
		}
	}
	if err := enqueueTaskReportTx(tx, pmID, content, TaskReportAuthorPref+roomID); err != nil {
		return err
	}
	for _, stamp := range stamps {
		res, err := tx.Exec(`UPDATE tasks SET reported = 1, updated_at = datetime('now')
			WHERE id = ? AND room_id = ? AND revision = ? AND result_at = ? AND reported = 0`,
			stamp.ID, roomID, stamp.Revision, stamp.ResultAt)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrTaskReportStale
		}
	}
	raw, err := json.Marshal(stamps)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO task_report_inflight (pm_id, stamps) VALUES (?, ?)
		ON CONFLICT(pm_id) DO UPDATE SET stamps = excluded.stamps`, pmID, string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateTaskReportInflight(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS task_report_inflight (
		pm_id TEXT PRIMARY KEY,
		stamps TEXT NOT NULL
	)`)
	return err
}

// LoadTaskReportInflight 讀出已交給總管、但還沒確認 CLI 讀到的那批回報。
func (db *DB) LoadTaskReportInflight(pmID string) ([]TaskReportStamp, error) {
	var raw string
	err := db.QueryRow(`SELECT stamps FROM task_report_inflight WHERE pm_id = ?`, pmID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var stamps []TaskReportStamp
	if err := json.Unmarshal([]byte(raw), &stamps); err != nil {
		return nil, err
	}
	return stamps, nil
}

// ClearTaskReportInflight 在 CLI 確認讀到 prompt 後丟掉進行中的回報紀錄。
func (db *DB) ClearTaskReportInflight(pmID string) error {
	_, err := db.Exec(`DELETE FROM task_report_inflight WHERE pm_id = ?`, pmID)
	return err
}

// UnmarkTaskReports 把指定結論改回未回報，讓之後能再送給總管。
func (db *DB) UnmarkTaskReports(stamps []TaskReportStamp) error {
	if len(stamps) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stamp := range stamps {
		if _, err := tx.Exec(`UPDATE tasks SET reported = 0, updated_at = datetime('now')
			WHERE id = ? AND revision = ? AND result_at = ?`, stamp.ID, stamp.Revision, stamp.ResultAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func enqueueTaskReportTx(tx *sql.Tx, sessionID, content, author string) error {
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sessions WHERE id = ?)`, sessionID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("總管會話不存在")
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM queued_messages WHERE session_id = ?`, sessionID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := tx.Exec(`UPDATE sessions SET queue_paused = 0 WHERE id = ?`, sessionID); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`INSERT INTO queued_messages (session_id, content, attachment_ids, author, source_session_id) VALUES (?, ?, '[]', ?, '')`,
		sessionID, content, author)
	return err
}
