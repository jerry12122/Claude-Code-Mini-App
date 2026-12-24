package db

import "strings"

// TaskRoomOpenSession 是尚未完成或停止的任務，連同會話狀態與未讀數。
type TaskRoomOpenSession struct {
	TaskID      string
	RoomID      string
	Phase       string
	ResultText  string
	Status      string
	UnreadCount int
}

// TaskRoomManagerSession 是任務空間目前的總管會話狀態與未讀數。
type TaskRoomManagerSession struct {
	RoomID      string
	PMID        string
	Status      string
	UnreadCount int
}

const sessionUnreadCountSQL = `(SELECT COUNT(*) FROM messages m WHERE m.session_id = s.id AND m.is_read = 0 AND m.status != 'pending' AND m.role != 'user' AND s.agent_type != 'telegram')`

// ListOpenTaskRoomSessions 一次查出未完成任務與會話。roomID 空白表示全部任務空間。
// 已完成與停止的任務不查，畫面狀態只看 phase。
func (db *DB) ListOpenTaskRoomSessions(roomID string) ([]TaskRoomOpenSession, error) {
	query := `SELECT t.id, t.room_id, t.phase, t.result_text, COALESCE(s.status, 'idle'),
		CASE WHEN s.id IS NULL THEN 0 ELSE ` + sessionUnreadCountSQL + ` END
		FROM tasks t
		LEFT JOIN sessions s ON s.id = t.session_id
		WHERE t.phase NOT IN ('done', 'stopped')`
	args := []any{}
	if roomID != "" {
		query += ` AND t.room_id = ?`
		args = append(args, roomID)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskRoomOpenSession{}
	for rows.Next() {
		var row TaskRoomOpenSession
		if err := rows.Scan(&row.TaskID, &row.RoomID, &row.Phase, &row.ResultText, &row.Status, &row.UnreadCount); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ListTaskRoomManagers 一次查出任務空間總管的狀態與未讀。roomID 空白表示全部。
func (db *DB) ListTaskRoomManagers(roomID string) ([]TaskRoomManagerSession, error) {
	query := `SELECT r.id, s.id, s.status, ` + sessionUnreadCountSQL + `
		FROM rooms r
		JOIN room_members rm ON rm.room_id = r.id AND rm.role = ?
		JOIN sessions s ON s.id = rm.session_id
		WHERE COALESCE(r.mode, 'workroom') = ?`
	args := []any{RoomRolePM, RoomModeTasks}
	if roomID != "" {
		query += ` AND r.id = ?`
		args = append(args, roomID)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskRoomManagerSession{}
	for rows.Next() {
		var row TaskRoomManagerSession
		if err := rows.Scan(&row.RoomID, &row.PMID, &row.Status, &row.UnreadCount); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// ReleaseAutoTaskManager 在總管不再屬於任務空間時，把仍叫「總管」的會話改成帶空間名稱。
// 使用者自己取的名字不改。有改名回 true。
func (db *DB) ReleaseAutoTaskManager(sessionID, roomName string) bool {
	if db == nil || sessionID == "" {
		return false
	}
	session, err := db.GetSession(sessionID)
	if err != nil || session.Name != "總管" {
		return false
	}
	name := "總管"
	if roomName = strings.TrimSpace(roomName); roomName != "" {
		name = "總管 · " + roomName
	}
	return db.UpdateSessionName(sessionID, name) == nil
}
