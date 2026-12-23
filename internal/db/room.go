package db

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// 成員仍是各自獨立的 session，role 同時決定工作室的派工方向。
const (
	RoomRolePM     = "pm"
	RoomRoleWorker = "worker"

	RoomTimelineDefaultLimit = 50
	RoomTimelineMaxLimit     = 200
)

var (
	ErrRoomNotFound = errors.New("工作室不存在")
	// ErrRoomSessionMissing 的訊息尾端帶有缺少的 session id（用 errors.Is 判斷、直接顯示）。
	ErrRoomSessionMissing = errors.New("成員 session 不存在")
)

// RoomMember 是寫入用的成員；Position 由寫入順序決定，傳入值會被忽略。
type RoomMember struct {
	SessionID string `json:"session_id"`
	Role      string `json:"role"`
	Position  int    `json:"position"`
}

// RoomMemberInfo 是讀出用的成員，帶所屬 session 的名稱、agent 類型與狀態。
// 佇列與錯誤是 session 上的可靠欄位；額度不在這裡，因為它屬於 provider 帳戶快取。
type RoomMemberInfo struct {
	RoomMember
	SessionName    string `json:"session_name"`
	AgentType      string `json:"agent_type"`
	AgentProfile   string `json:"agent_profile"`
	Status         string `json:"status"`
	QueuePaused    bool   `json:"queue_paused"`
	QueueLength    int    `json:"queue_length"`
	LastError      string `json:"last_error,omitempty"`
	LastErrorAt    string `json:"last_error_at,omitempty"`
	ShellPending   string `json:"-"`
	PendingDenials string `json:"-"`
}

// RoomHandoffPreview 是交接前可顯示的現任 PM 狀態。暫停與私人佇列不會被這份預覽改寫。
type RoomHandoffPreview struct {
	Name    string
	Inputs  int
	Reports int
	Queue   int
	Busy    bool
	Paused  bool
}

type Room struct {
	ID           string
	Name         string
	CreatedAt    string
	Mode         string
	TaskDefaults string
	Members      []RoomMemberInfo
}

type RoomSummary struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	CreatedAt    string   `json:"created_at"`
	Mode         string   `json:"mode"`
	TaskDefaults string   `json:"task_defaults,omitempty"`
	MemberCount  int      `json:"member_count"`
	Status       string   `json:"status"`
	MemberIDs    []string `json:"member_ids,omitempty"`
}

// migrateRooms 建立工作室兩張表。role 用 CHECK 把關，即使上層漏驗證也寫不進非法角色。
// 沒有外鍵：整個專案都不啟用 foreign_keys，session 刪除時由 DeleteSession 明確清掉成員身分。
func (db *DB) migrateRooms() error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS rooms (
			id         TEXT PRIMARY KEY,
			name       TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT (datetime('now'))
		);
		CREATE TABLE IF NOT EXISTS room_members (
			room_id    TEXT    NOT NULL,
			session_id TEXT    NOT NULL,
			role       TEXT    NOT NULL CHECK (role IN ('pm', 'worker')),
			position   INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (room_id, session_id)
		);
		CREATE INDEX IF NOT EXISTS idx_room_members_session ON room_members (session_id);
		-- Preserve legacy rooms and keep the first configured PM when migrating.
		UPDATE room_members AS member SET role = 'worker'
		WHERE role = 'pm' AND rowid != (SELECT first.rowid FROM room_members first
			WHERE first.room_id = member.room_id AND first.role = 'pm' ORDER BY first.position, first.rowid LIMIT 1);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_room_one_pm ON room_members(room_id) WHERE role = 'pm';
		CREATE TABLE IF NOT EXISTS room_memos (
			room_id TEXT PRIMARY KEY, text TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE IF NOT EXISTS room_jobs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			room_id TEXT NOT NULL, pm_id TEXT NOT NULL, worker_id TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT (datetime('now')),
			assistant_id INTEGER NOT NULL DEFAULT 0,
			outcome TEXT NOT NULL DEFAULT '', reported INTEGER NOT NULL DEFAULT 0,
			attention TEXT NOT NULL DEFAULT ''
		);
		CREATE UNIQUE INDEX IF NOT EXISTS idx_room_jobs_active_worker ON room_jobs(worker_id) WHERE outcome = '';
		CREATE INDEX IF NOT EXISTS idx_room_jobs_room ON room_jobs(room_id, id);
		CREATE INDEX IF NOT EXISTS idx_room_jobs_reply ON room_jobs(assistant_id) WHERE assistant_id > 0;
	`)
	return err
}

// CreateRoom 在同一個交易內建立工作室與成員；任何一個 session 不存在就整筆回滾。
func (db *DB) CreateRoom(name string, members []RoomMember) (*Room, error) {
	id := uuid.New().String()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO rooms (id, name) VALUES (?, ?)`, id, name); err != nil {
		return nil, err
	}
	if err := replaceRoomMembers(tx, id, members); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return db.GetRoom(id)
}

// UpdateRoom 改名與／或整批取代成員（nil＝不動）。成員以傳入順序重排 position。
func (db *DB) UpdateRoom(id string, name *string, members *[]RoomMember, expectedPM ...string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRow(`SELECT 1 FROM rooms WHERE id = ?`, id).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRoomNotFound
		}
		return err
	}
	if name != nil {
		if _, err := tx.Exec(`UPDATE rooms SET name = ? WHERE id = ?`, *name, id); err != nil {
			return err
		}
	}
	if members != nil {
		if len(expectedPM) > 0 {
			previous, err := roomMemberPM(tx, id)
			if err != nil {
				return err
			}
			if previous != expectedPM[0] {
				return ErrRoomPMChanged
			}
		}
		if err := replaceRoomMembers(tx, id, *members); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func replaceRoomMembers(tx *sql.Tx, roomID string, members []RoomMember) error {
	oldPM, err := roomMemberPM(tx, roomID)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM room_members WHERE room_id = ?`, roomID); err != nil {
		return err
	}
	var newPM string
	for i, m := range members {
		var one int
		if err := tx.QueryRow(`SELECT 1 FROM sessions WHERE id = ?`, m.SessionID).Scan(&one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %s", ErrRoomSessionMissing, m.SessionID)
			}
			return err
		}
		if m.Role == RoomRolePM {
			if newPM != "" {
				return ErrRoomPM
			}
			newPM = m.SessionID
			var eligible bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sessions s WHERE s.id = ? AND s.agent_type != 'telegram'
				AND s.input_mode = 'agent' AND NOT EXISTS(SELECT 1 FROM room_members WHERE session_id = s.id AND role = 'pm')
				AND NOT EXISTS(SELECT 1 FROM room_jobs WHERE worker_id = s.id AND outcome = ''))`, newPM).Scan(&eligible); err != nil {
				return err
			}
			if !eligible {
				return ErrRoomPM
			}
		}
		if _, err := tx.Exec(`INSERT INTO room_members (room_id, session_id, role, position) VALUES (?, ?, ?, ?)`,
			roomID, m.SessionID, m.Role, i); err != nil {
			return err
		}
	}
	if oldPM != "" && oldPM != newPM {
		if newPM == "" {
			return ErrRoomPM
		}
		var busy bool
		if err := tx.QueryRow(`SELECT status != 'idle' OR TRIM(shell_pending) != '' OR TRIM(pending_denials) != '' FROM sessions WHERE id = ?`, oldPM).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return ErrRoomHandoffBusy
		}
		if err := recordRoomHandoff(tx, roomID, oldPM, newPM); err != nil {
			return err
		}
	}
	return nil
}

// 只移交這個工作室尚未處理的輸入；不帶走舊 PM 的私人佇列、暫停狀態或授權。
func handoffRoomInputs(tx *sql.Tx, roomID, oldPM, newPM string) error {
	var grouped bool
	// 會話範圍的混合批次也可能含本室項目；搬走一部分會讓整批永遠送不出去。
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM queue_batches WHERE room_id=? AND session_id=? AND state='pending')
		OR EXISTS(SELECT 1 FROM queued_messages WHERE session_id=? AND batch_id!='' AND author IN (?, ?, ?))`,
		roomID, oldPM, oldPM, RoomUserAuthorPrefix+roomID, "room-report:"+roomID, TaskReportAuthorPref+roomID).Scan(&grouped); err != nil {
		return err
	}
	if grouped {
		return ErrRoomHandoffBusy
	}
	author := RoomUserAuthorPrefix + roomID
	// 附件保留原本的儲存位置與舊訊息連結，只授予新 PM 使用這批附件的權限。
	if _, err := tx.Exec(`INSERT INTO attachment_access (session_id, attachment_id)
		SELECT DISTINCT ?, a.id FROM queued_messages q, json_each(q.attachment_ids) j
		JOIN attachments a ON a.id = j.value
		WHERE q.session_id = ? AND q.author = ? AND (a.session_id = ? OR EXISTS
		(SELECT 1 FROM attachment_access g WHERE g.session_id = ? AND g.attachment_id = a.id))
		ON CONFLICT DO NOTHING`, newPM, oldPM, author, oldPM, oldPM); err != nil {
		return err
	}
	var conflict bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM input_receipts old JOIN input_receipts next
		ON next.session_id = ? AND next.actor = old.actor AND next.request_id = old.request_id
		WHERE old.session_id = ? AND old.actor = ? AND next.digest != old.digest)`, newPM, oldPM, author).Scan(&conflict); err != nil {
		return err
	}
	if conflict {
		return ErrInputConflict
	}
	if _, err := tx.Exec(`INSERT INTO input_receipts (session_id, actor, request_id, digest)
		SELECT ?, actor, request_id, digest FROM input_receipts WHERE session_id = ? AND actor = ?
		ON CONFLICT DO NOTHING`, newPM, oldPM, author); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE queued_messages SET session_id = ? WHERE session_id = ? AND author IN (?, ?, ?)`,
		newPM, oldPM, author, "room-report:"+roomID, TaskReportAuthorPref+roomID)
	return err
}

// recordRoomHandoff 先數要移交的群聊項目，再移動佇列，並留下一則系統交接紀錄。
// 新 PM 的暫停與私人佇列不在這次交易裡改動。
func recordRoomHandoff(tx *sql.Tx, roomID, oldPM, newPM string) error {
	inputs, reports, err := roomTransferCounts(tx, roomID, oldPM)
	if err != nil {
		return err
	}
	if err := handoffRoomInputs(tx, roomID, oldPM, newPM); err != nil {
		return err
	}
	var oldName, newName string
	if err := tx.QueryRow(`SELECT COALESCE(name, '') FROM sessions WHERE id = ?`, oldPM).Scan(&oldName); err != nil {
		return err
	}
	if err := tx.QueryRow(`SELECT COALESCE(name, '') FROM sessions WHERE id = ?`, newPM).Scan(&newName); err != nil {
		return err
	}
	if oldName == "" {
		oldName = "原 PM"
	}
	if newName == "" {
		newName = "新 PM"
	}
	text := fmt.Sprintf("PM 由「%s」交接給「%s」。移交群聊輸入 %d 則、回報 %d 則。新 PM 自己的暫停與私人佇列沒有改動。", oldName, newName, inputs, reports)
	_, err = tx.Exec(`INSERT INTO messages (session_id, role, content, status, author) VALUES (?, 'system', ?, 'done', ?)`,
		newPM, text, "room-handoff:"+roomID)
	return err
}

// FirstTurnAfterHandoff 表示這則使用者訊息是該工作室交接提交後的接任首輪。
// 沒有成功寫入的交接紀錄就不是；其後再來的使用者訊息也不再算。
func (db *DB) FirstTurnAfterHandoff(sessionID, roomID string, userMsgID int64) (bool, error) {
	if userMsgID <= 0 {
		return false, nil
	}
	var handoffID int64
	err := db.QueryRow(`SELECT id FROM messages WHERE session_id = ? AND role = 'system' AND author = ? ORDER BY id DESC LIMIT 1`,
		sessionID, "room-handoff:"+roomID).Scan(&handoffID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var earlier int
	if err := db.QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id = ? AND role = 'user' AND id > ? AND id < ?`,
		sessionID, handoffID, userMsgID).Scan(&earlier); err != nil {
		return false, err
	}
	return earlier == 0 && userMsgID > handoffID, nil
}

func roomTransferCounts(tx *sql.Tx, roomID, sessionID string) (inputs, reports int, err error) {
	err = tx.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN author = ? THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN author IN (?, ?) THEN 1 ELSE 0 END), 0)
		FROM queued_messages WHERE session_id = ?`,
		RoomUserAuthorPrefix+roomID, "room-report:"+roomID, TaskReportAuthorPref+roomID, sessionID).Scan(&inputs, &reports)
	return inputs, reports, err
}

// RoomHandoffPreview 讀現任 PM 的移交數量與是否能交接。不寫入、不解除暫停。
func (db *DB) RoomHandoffPreview(roomID, pmID string) (RoomHandoffPreview, error) {
	var out RoomHandoffPreview
	var paused, busy int
	err := db.QueryRow(`SELECT COALESCE(name, ''), queue_paused,
		CASE WHEN status != 'idle' OR TRIM(shell_pending) != '' OR TRIM(pending_denials) != '' THEN 1 ELSE 0 END,
		(SELECT COUNT(*) FROM queued_messages WHERE session_id = sessions.id)
		FROM sessions WHERE id = ?`, pmID).Scan(&out.Name, &paused, &busy, &out.Queue)
	if err != nil {
		return out, err
	}
	out.Paused = paused != 0
	out.Busy = busy != 0
	tx, err := db.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out.Inputs, out.Reports, err = roomTransferCounts(tx, roomID, pmID)
	return out, err
}

func roomMemberPM(tx *sql.Tx, roomID string) (string, error) {
	var id string
	err := tx.QueryRow("SELECT session_id FROM room_members WHERE room_id = ? AND role = 'pm'", roomID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// SessionRoomIDs 回傳這個 session 目前加入的工作室。結案重置用來拒絕共用會話。
func (db *DB) SessionRoomIDs(sessionID string) ([]string, error) {
	rows, err := db.Query(`SELECT room_id FROM room_members WHERE session_id = ? ORDER BY room_id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// DeleteRoom removes the room and its unstarted inputs while preserving sessions and their history.
func (db *DB) DeleteRoom(id string) error { return db.deleteRoom(id, "") }

// DeleteRoomAsPM 同 DeleteRoom，但在同一個交易內確認 pmID 仍是這個工作室的現任 PM；
// scope 檢查之後若 PM 已交接，回 ErrRoomPM 而不刪除。
func (db *DB) DeleteRoomAsPM(id, pmID string, approval ...string) error {
	return db.deleteRoom(id, pmID, approval...)
}

func (db *DB) deleteRoom(id, expectedPM string, approval ...string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if len(approval) > 0 {
		if err := consumeOperation(tx, approval[0], "room_delete", id, expectedPM, id); err != nil {
			return err
		}
		if err := idleCleanupRoom(tx, id, expectedPM); err != nil {
			return err
		}
	}
	if expectedPM != "" {
		var pmRoom string
		if err := tx.QueryRow("SELECT room_id FROM ("+roomPMQuery+") WHERE session_id = ?", expectedPM).Scan(&pmRoom); err != nil || pmRoom != id {
			return ErrRoomPM
		}
	}
	res, err := tx.Exec(`DELETE FROM rooms WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRoomNotFound
	}
	if _, err := tx.Exec(`DELETE FROM room_members WHERE room_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM room_memos WHERE room_id = ?`, id); err != nil {
		return err
	}
	// 混合批次若含本室項目，整批解組，剩下的訊息照常逐筆或重新併批。
	if _, err := tx.Exec(`UPDATE queue_batches SET state='cancelled' WHERE state='pending' AND id IN
		(SELECT batch_id FROM queued_messages WHERE author IN (?, ?, ?))`, RoomUserAuthorPrefix+id, "room-report:"+id, TaskReportAuthorPref+id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE queued_messages SET batch_id='' WHERE batch_id IN (SELECT id FROM queue_batches WHERE state='cancelled')`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM queued_messages WHERE author IN (?, ?, ?)
		OR EXISTS (SELECT 1 FROM room_jobs j WHERE j.room_id = ? AND j.worker_id = queued_messages.session_id
			AND queued_messages.author = 'room-job:' || j.id)`, RoomUserAuthorPrefix+id, "room-report:"+id, TaskReportAuthorPref+id, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM room_jobs WHERE room_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE queue_batches SET state='cancelled' WHERE room_id=? AND state='pending'`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func roomAggregateStatus(statuses []string) string {
	rank := func(st string) int {
		switch st {
		case SessionStatusAwaitingConfirm:
			return 4
		case SessionStatusAwaitingInput:
			return 3
		case SessionStatusAwaitingShellConfirm:
			return 2
		case SessionStatusRunning:
			return 1
		default:
			return 0
		}
	}
	best := SessionStatusIdle
	bestRank := 0
	for _, st := range statuses {
		if r := rank(st); r > bestRank {
			bestRank = r
			best = st
		}
	}
	return best
}

// ListRooms 新到舊。member_count 只算 session 仍存在的成員，status 取成員中最高優先狀態。
func (db *DB) ListRooms() ([]*RoomSummary, error) {
	rows, err := db.Query(`SELECT r.id, r.name, r.created_at, COALESCE(r.mode, 'workroom'), COALESCE(r.task_defaults, '{}'), COALESCE(m.session_id, ''), COALESCE(m.status, '')
		FROM rooms r
		LEFT JOIN (
			SELECT rm.room_id, rm.session_id, s.status, rm.position
			FROM room_members rm
			JOIN sessions s ON s.id = rm.session_id
		) m ON m.room_id = r.id
		ORDER BY r.created_at DESC, r.rowid DESC, m.position, m.session_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*RoomSummary
	byID := make(map[string]*RoomSummary)
	statuses := make(map[string][]string)
	for rows.Next() {
		var id, name, createdAt, mode, defaults, sessionID, status string
		if err := rows.Scan(&id, &name, &createdAt, &mode, &defaults, &sessionID, &status); err != nil {
			return nil, err
		}
		r, ok := byID[id]
		if !ok {
			if mode == "" {
				mode = RoomModeWorkroom
			}
			r = &RoomSummary{ID: id, Name: name, CreatedAt: createdAt, Mode: mode, TaskDefaults: defaults}
			byID[id] = r
			out = append(out, r)
		}
		if sessionID != "" {
			r.MemberCount++
			r.MemberIDs = append(r.MemberIDs, sessionID)
			statuses[id] = append(statuses[id], status)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, r := range out {
		r.Status = roomAggregateStatus(statuses[r.ID])
	}
	return out, nil
}

// GetRoom 回工作室與成員清單。以 JOIN sessions 讀取，所以就算有殘留的孤兒成員列也不會出現。
func (db *DB) GetRoom(id string) (*Room, error) {
	return getRoom(db.DB, id)
}

type roomReader interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func getRoom(reader roomReader, id string) (*Room, error) {
	var r Room
	err := reader.QueryRow(`SELECT id, name, created_at, COALESCE(mode, 'workroom'), COALESCE(task_defaults, '{}') FROM rooms WHERE id = ?`, id).Scan(&r.ID, &r.Name, &r.CreatedAt, &r.Mode, &r.TaskDefaults)
	if r.Mode == "" {
		r.Mode = RoomModeWorkroom
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRoomNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := reader.Query(`SELECT rm.session_id, rm.role, rm.position, s.name, s.agent_type, s.agent_profile, s.status,
		s.queue_paused, COALESCE(s.last_error_text, ''), COALESCE(s.last_error_at, ''),
		(SELECT COUNT(*) FROM queued_messages q WHERE q.session_id = s.id),
		COALESCE(s.shell_pending, ''), COALESCE(s.pending_denials, '')
		FROM room_members rm JOIN sessions s ON s.id = rm.session_id
		WHERE rm.room_id = ? ORDER BY rm.position, rm.session_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r.Members = []RoomMemberInfo{}
	for rows.Next() {
		var m RoomMemberInfo
		var paused int
		if err := rows.Scan(&m.SessionID, &m.Role, &m.Position, &m.SessionName, &m.AgentType, &m.AgentProfile, &m.Status,
			&paused, &m.LastError, &m.LastErrorAt, &m.QueueLength, &m.ShellPending, &m.PendingDenials); err != nil {
			return nil, err
		}
		m.QueuePaused = paused != 0
		r.Members = append(r.Members, m)
	}
	return &r, rows.Err()
}
