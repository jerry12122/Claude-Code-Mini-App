package db

import (
	"database/sql"
	"errors"
	"fmt"
)

// RecordInputReceipt 只寫入接受紀錄，不把訊息排進佇列。插話已直接交給正在跑的回合時使用。
func (db *DB) RecordInputReceipt(sessionID, actor, requestID, content, author string, ids []string) (duplicate bool, err error) {
	if requestID == "" || len(requestID) > 128 {
		return false, fmt.Errorf("訊息 ID 必須介於 1 到 128 bytes")
	}
	digest := inputDigest(content, author, ids)
	res, err := db.Exec(`INSERT INTO input_receipts (session_id, actor, request_id, digest)
		SELECT id, ?, ?, ? FROM sessions WHERE id = ?
		ON CONFLICT(session_id, actor, request_id) DO NOTHING`, actor, requestID, digest, sessionID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	var previous string
	if err := db.QueryRow(`SELECT digest FROM input_receipts WHERE session_id = ? AND actor = ? AND request_id = ?`, sessionID, actor, requestID).Scan(&previous); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("session 不存在")
		}
		return false, err
	}
	if previous != digest {
		return false, ErrInputConflict
	}
	return true, nil
}

// SteerRecapBefore 收集 beforeID 之前、上一則非插話 user 訊息之後的插話內容。
// 下一輪 resume 時補進 prompt，避免 CLI 沒把插話寫進對話紀錄。
func (db *DB) SteerRecapBefore(sessionID string, beforeID int64) (string, error) {
	var prev sql.NullInt64
	if err := db.QueryRow(`SELECT MAX(id) FROM messages WHERE session_id = ? AND role = 'user' AND COALESCE(kind, '') != ? AND id < ?`,
		sessionID, MessageKindSteer, beforeID).Scan(&prev); err != nil {
		return "", err
	}
	after := int64(0)
	if prev.Valid {
		after = prev.Int64
	}
	var recap string
	err := db.QueryRow(`SELECT COALESCE(group_concat(content, char(10)), '') FROM messages
		WHERE session_id = ? AND role = 'user' AND kind = ? AND id > ? AND id < ?`,
		sessionID, MessageKindSteer, after, beforeID).Scan(&recap)
	return recap, err
}
