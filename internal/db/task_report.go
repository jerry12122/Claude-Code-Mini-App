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
	raw, err := json.Marshal(stamps)
	if err != nil {
		return err
	}
	if err := enqueueTaskReportTx(tx, pmID, content, TaskReportAuthorPref+roomID, string(raw)); err != nil {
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
	return tx.Commit()
}

func migrateTaskReportInflight(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS task_report_inflight (
		pm_id TEXT PRIMARY KEY,
		stamps TEXT NOT NULL
	)`)
	return err
}

func migrateTaskReportQueueStamps(tx *sql.Tx) error {
	if err := addQueuedColumn(tx, "report_stamps", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addMessageColumn(tx, "report_stamps", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS task_report_hold (
		pm_id TEXT PRIMARY KEY
	)`)
	return err
}

// MessageReportStamps 讀出這一則使用者訊息帶著的未確認回報。
func (db *DB) MessageReportStamps(sessionID string, id int64) ([]TaskReportStamp, error) {
	var raw string
	err := db.QueryRow(`SELECT COALESCE(report_stamps, '') FROM messages WHERE session_id = ? AND id = ?`, sessionID, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeTaskReportStamps(raw)
}

// ClearMessageReportStamps 在 CLI 確認讀到 prompt 後丟掉這一輪的回報紀錄。
func (db *DB) ClearMessageReportStamps(sessionID string) error {
	_, err := db.Exec(`UPDATE messages SET report_stamps = '' WHERE session_id = ? AND report_stamps != ''`, sessionID)
	return err
}

// LoadTaskReportInflight 讀出舊版「一總管一列」的進行中回報，啟動復原時仍要處理。
func (db *DB) LoadTaskReportInflight(pmID string) ([]TaskReportStamp, error) {
	var raw string
	err := db.QueryRow(`SELECT stamps FROM task_report_inflight WHERE pm_id = ?`, pmID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeTaskReportStamps(raw)
}

// ClearTaskReportInflight 清掉舊版進行中回報列。
func (db *DB) ClearTaskReportInflight(pmID string) error {
	_, err := db.Exec(`DELETE FROM task_report_inflight WHERE pm_id = ?`, pmID)
	return err
}

// HoldTaskReports 在停止或這一輪失敗後擋住自動重送。
func (db *DB) HoldTaskReports(pmID string) error {
	_, err := db.Exec(`INSERT INTO task_report_hold (pm_id) VALUES (?) ON CONFLICT(pm_id) DO NOTHING`, pmID)
	return err
}

// ClearTaskReportHold 在使用者送訊息、按繼續，或總管之後成功一輪時解除擋住。
func (db *DB) ClearTaskReportHold(pmID string) error {
	_, err := db.Exec(`DELETE FROM task_report_hold WHERE pm_id = ?`, pmID)
	return err
}

// TaskReportHeld 表示這個總管的未回報結果暫時不要自動再送。
func (db *DB) TaskReportHeld(pmID string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM task_report_hold WHERE pm_id = ?`, pmID).Scan(&n)
	return n > 0, err
}

// MarkTaskReports 在插話 Ack 成功後把這批結論標成已回報。對不上的列略過，避免蓋掉更新後的結論。
func (db *DB) MarkTaskReports(roomID string, stamps []TaskReportStamp) error {
	if len(stamps) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
	return tx.Commit()
}

// TaskReportStampsMatch 核對這批結論仍是交出的那一版且尚未回報。
func (db *DB) TaskReportStampsMatch(roomID string, stamps []TaskReportStamp) error {
	if len(stamps) == 0 {
		return errors.New("回報資料不完整")
	}
	for _, stamp := range stamps {
		var revision, reported int
		var resultAt, resultText string
		err := db.QueryRow(`SELECT revision, result_at, result_text, reported FROM tasks WHERE id = ? AND room_id = ?`, stamp.ID, roomID).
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
	return nil
}

// CountQueuedTaskReports 回傳佇列裡尚未送出的任務回報筆數。
func (db *DB) CountQueuedTaskReports(sessionID string) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM queued_messages WHERE session_id = ? AND author LIKE ?`, sessionID, TaskReportAuthorPref+"%").Scan(&n)
	return n, err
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

// RecoverUnconfirmedTaskReports 把已離開佇列、CLI 也還沒確認讀到的回報改回未回報。
func (db *DB) RecoverUnconfirmedTaskReports() error {
	rows, err := db.Query(`SELECT session_id, report_stamps FROM messages WHERE report_stamps != ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pending struct {
		sessionID string
		stamps    []TaskReportStamp
	}
	var items []pending
	for rows.Next() {
		var sessionID, raw string
		if err := rows.Scan(&sessionID, &raw); err != nil {
			return err
		}
		stamps, err := decodeTaskReportStamps(raw)
		if err != nil {
			return err
		}
		items = append(items, pending{sessionID: sessionID, stamps: stamps})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	inflight, err := db.Query(`SELECT pm_id, stamps FROM task_report_inflight`)
	if err != nil {
		return err
	}
	defer inflight.Close()
	for inflight.Next() {
		var pmID, raw string
		if err := inflight.Scan(&pmID, &raw); err != nil {
			return err
		}
		stamps, err := decodeTaskReportStamps(raw)
		if err != nil {
			return err
		}
		items = append(items, pending{sessionID: pmID, stamps: stamps})
	}
	if err := inflight.Err(); err != nil {
		return err
	}

	seen := map[string]struct{}{}
	for _, item := range items {
		if err := db.UnmarkTaskReports(item.stamps); err != nil {
			return err
		}
		if _, ok := seen[item.sessionID]; ok {
			continue
		}
		seen[item.sessionID] = struct{}{}
		if err := db.ClearMessageReportStamps(item.sessionID); err != nil {
			return err
		}
		if err := db.ClearTaskReportInflight(item.sessionID); err != nil {
			return err
		}
	}
	return nil
}

func enqueueTaskReportTx(tx *sql.Tx, sessionID, content, author, stamps string) error {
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
		var paused int
		if err := tx.QueryRow(`SELECT queue_paused FROM sessions WHERE id = ?`, sessionID).Scan(&paused); err != nil {
			return err
		}
		// 暫停中的空佇列保持暫停，畫面才能顯示「有任務結果等著交給總管」並讓使用者按繼續。
		if paused == 0 {
			if _, err := tx.Exec(`UPDATE sessions SET queue_paused = 0 WHERE id = ?`, sessionID); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec(`INSERT INTO queued_messages (session_id, content, attachment_ids, author, source_session_id, report_stamps) VALUES (?, ?, '[]', ?, '', ?)`,
		sessionID, content, author, stamps)
	return err
}

func decodeTaskReportStamps(raw string) ([]TaskReportStamp, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var stamps []TaskReportStamp
	if err := json.Unmarshal([]byte(raw), &stamps); err != nil {
		return nil, err
	}
	return stamps, nil
}

func mergeTaskReportStamps(parts ...string) (string, error) {
	var out []TaskReportStamp
	seen := map[string]struct{}{}
	for _, part := range parts {
		stamps, err := decodeTaskReportStamps(part)
		if err != nil {
			return "", err
		}
		for _, stamp := range stamps {
			key := stamp.ID + "\x00" + stamp.ResultAt
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, stamp)
		}
	}
	if len(out) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
