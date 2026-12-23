package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrInputConflict = errors.New("訊息 ID 已用於不同內容")

func inputDigest(content, author string, ids []string) string {
	if ids == nil {
		ids = []string{}
	}
	b, _ := json.Marshal([]any{content, author, ids})
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}

// InputAccepted also rejects reuse of an ID for a different payload.
// Receipts outlive queue/history deletion, so a delayed retry cannot rerun old work.
func (db *DB) InputAccepted(sessionID, actor, requestID, content, author string, ids []string) (bool, error) {
	var digest string
	err := db.QueryRow(`SELECT digest FROM input_receipts WHERE session_id = ? AND actor = ? AND request_id = ?`, sessionID, actor, requestID).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if digest != inputDigest(content, author, ids) {
		return false, ErrInputConflict
	}
	return true, nil
}

// AcceptInput atomically records acceptance and queues the work. A crash between
// commit and acknowledgement leaves one recoverable queue item, never a receipt alone.
func (db *DB) AcceptInput(sessionID, actor, requestID, content, author string, ids []string) (duplicate bool, err error) {
	return db.acceptInput(sessionID, actor, requestID, content, author, ids, "", false, false)
}

// AcceptInputKeepPaused 把插話改排隊，但不清掉使用者按停止留下的暫停。
func (db *DB) AcceptInputKeepPaused(sessionID, actor, requestID, content, author string, ids []string) (duplicate bool, err error) {
	return db.acceptInput(sessionID, actor, requestID, content, author, ids, "", false, true)
}

// AcceptInputCancelQuota 把新訊息的 receipt、佇列與取消舊自動復原放在同一筆交易。
// 取消失敗時整筆回滾，不留 receipt 或佇列，呼叫端可以用原來的 request_id 再試。
// 同一個 request_id 的重送是重複接受，不取消、也不推進世代。
func (db *DB) AcceptInputCancelQuota(sessionID, actor, requestID, content, author string, ids []string) (duplicate bool, err error) {
	return db.acceptInput(sessionID, actor, requestID, content, author, ids, "", true, false)
}

func (db *DB) AcceptRoomInput(roomID, pmID, requestID, content string, ids []string) error {
	author := RoomUserAuthorPrefix + roomID
	_, err := db.acceptInput(pmID, author, requestID, content, author, ids, roomID, false, false)
	return err
}

func (db *DB) acceptInput(sessionID, actor, requestID, content, author string, ids []string, roomID string, cancelQuota, keepPaused bool) (duplicate bool, err error) {
	if requestID == "" || len(requestID) > 128 {
		return false, fmt.Errorf("訊息 ID 必須介於 1 到 128 bytes")
	}
	if _, err := db.ResolveAttachments(sessionID, ids); err != nil {
		return false, err
	}
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if roomID != "" {
		if err := requireExecForAutomatedInput(tx, sessionID); err != nil {
			return false, err
		}
	}
	digest := inputDigest(content, author, ids)
	query := `INSERT INTO input_receipts (session_id, actor, request_id, digest)
		SELECT id, ?, ?, ? FROM sessions WHERE id = ?`
	args := []any{actor, requestID, digest, sessionID}
	if roomID != "" {
		query += " AND id IN (SELECT session_id FROM (" + roomPMQuery + ") WHERE room_id = ?)"
		args = append(args, roomID)
	}
	res, err := tx.Exec(query+` ON CONFLICT(session_id, actor, request_id) DO NOTHING`, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		var previous string
		if err := tx.QueryRow(`SELECT digest FROM input_receipts WHERE session_id = ? AND actor = ? AND request_id = ?`, sessionID, actor, requestID).Scan(&previous); err != nil {
			if roomID != "" && errors.Is(err, sql.ErrNoRows) {
				return false, ErrRoomPM
			}
			return false, err
		}
		if previous != digest {
			return false, ErrInputConflict
		}
		return true, nil
	}
	if !keepPaused {
		if _, err := tx.Exec(`UPDATE sessions SET queue_paused = 0 WHERE id = ? AND NOT EXISTS (SELECT 1 FROM queued_messages WHERE session_id = ? AND author NOT LIKE ?)`, sessionID, sessionID, TaskReportAuthorPref+"%"); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO queued_messages (session_id, content, attachment_ids, author, input_request_id) VALUES (?, ?, ?, ?, ?)`, sessionID, content, attachmentIDsJSON(ids), author, requestID); err != nil {
		return false, err
	}
	if cancelQuota {
		if err := execCancelQuotaResume(tx, sessionID); err != nil {
			return false, err
		}
	}
	return false, tx.Commit()
}
