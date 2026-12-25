package db

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
)

func (db *DB) DeleteSessionApproved(id, roomID, pmID, approval string) error {
	return db.deleteSession(id, roomID, pmID, &approval)
}

func (db *DB) deleteSession(id, roomID, pmID string, approval *string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if approval != nil {
		if err := consumeOperation(tx, *approval, "delete_session", roomID, pmID, id); err != nil {
			return err
		}
		if err := idleCleanupTarget(tx, id); err != nil {
			return err
		}
	}
	if err := deleteSessionRows(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// 與原本 UI 刪除共用清理清單；呼叫端負責交易（任何錯誤連批准的消耗一起回滾）。
func deleteSessionRows(tx *sql.Tx, id string) error {
	for _, q := range []string{
		`DELETE FROM input_receipts WHERE session_id=?`,
		`DELETE FROM schedules WHERE session_id=?`,
		`DELETE FROM messages WHERE session_id=?`,
		`DELETE FROM queued_messages WHERE session_id=?`,
		`DELETE FROM queue_batches WHERE session_id=?`,
		`DELETE FROM attachment_access WHERE session_id=?`,
		`DELETE FROM attachments WHERE session_id=? AND NOT EXISTS(SELECT 1 FROM attachment_access WHERE attachment_id=attachments.id)`,
		`DELETE FROM room_members WHERE session_id=?`,
		`UPDATE shares SET revoked=1 WHERE session_id=?`,
		`DELETE FROM sessions WHERE id=?`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

const maxSessionBatch = 50

// SessionBatchKey 把一批要刪的 session 變成固定寫法（排序、不重複、1–50 筆），批准就綁這個寫法。
func SessionBatchKey(ids []string) (string, error) {
	if len(ids) == 0 || len(ids) > maxSessionBatch {
		return "", errors.New("批次必須是 1–50 位 session")
	}
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	for i, id := range sorted {
		if id == "" || strings.Contains(id, ",") || (i > 0 && id == sorted[i-1]) {
			return "", errors.New("批次名單含空白、逗號或重複的 session id")
		}
	}
	return strings.Join(sorted, ","), nil
}

// DeleteSessionsApproved 以一次批准、同一個交易刪除整批；任何一筆不合格就整批不動，批准也不消耗。
func (db *DB) DeleteSessionsApproved(ids []string, roomID, pmID, approval string) error {
	key, err := SessionBatchKey(ids)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := consumeOperation(tx, approval, "delete_sessions", roomID, pmID, key); err != nil {
		return err
	}
	for _, id := range strings.Split(key, ",") {
		if err := idleCleanupTarget(tx, id); err != nil {
			return err
		}
		if err := deleteSessionRows(tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
