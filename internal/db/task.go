package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const (
	RoomModeWorkroom = "workroom"
	RoomModeTasks    = "tasks"

	TaskCreatedByUser    = "user"
	TaskCreatedByManager = "manager"
	TaskReportAuthorPref = "task-report:"
)

// IsTaskReportAuthor 判斷作者是不是任務回報（含升級前已寫入的舊列）。
func IsTaskReportAuthor(author string) bool {
	return strings.HasPrefix(author, TaskReportAuthorPref)
}

var (
	ErrTaskNotFound     = errors.New("任務不存在")
	ErrTaskRevision     = errors.New("任務已被更新，請重新整理後再試")
	ErrTaskRoomMode     = errors.New("只有任務空間可以建立任務")
	ErrInvalidRoomMode  = errors.New("空間模式只能是 workroom 或 tasks")
	ErrInvalidTaskPhase = errors.New("無效的任務階段")
)

// Task 是任務空間裡的一筆工作。畫面狀態不落庫，由呼叫端用 phase 與會話狀態計算。
type Task struct {
	ID             string
	RoomID         string
	ParentID       string
	SessionID      string
	Title          string
	Goal           string
	UserText       string
	AgentType      string
	Model          string
	Effort         string
	PermissionMode string
	WorkDir        string
	Branch         string
	ParallelOK     bool
	Phase          string
	ResultText     string
	ResultAt       string
	Revision       int
	CreatedBy      string
	CreatedAt      string
	UpdatedAt      string
	Reported       bool
}

// TaskMember 是任務成員進出紀錄。left_at 空白表示仍在任務中。
type TaskMember struct {
	TaskID    string `json:"task_id"`
	SessionID string `json:"session_id"`
	AgentType string `json:"agent_type"`
	Model     string `json:"model"`
	JoinedAt  string `json:"joined_at"`
	LeftAt    string `json:"left_at,omitempty"`
}

func ValidRoomMode(mode string) bool {
	return mode == RoomModeWorkroom || mode == RoomModeTasks
}

func NormalizeRoomMode(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return RoomModeWorkroom
	}
	return mode
}

func NormalizeTaskDefaults(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}", nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return "", errors.New("task_defaults 必須是 JSON 物件")
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (db *DB) SetRoomMode(id, mode, defaults string) error {
	mode = NormalizeRoomMode(mode)
	if !ValidRoomMode(mode) {
		return ErrInvalidRoomMode
	}
	norm, err := NormalizeTaskDefaults(defaults)
	if err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE rooms SET mode = ?, task_defaults = ? WHERE id = ?`, mode, norm, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrRoomNotFound
	}
	return nil
}

func (db *DB) RoomMode(id string) (mode, defaults string, err error) {
	err = db.QueryRow(`SELECT COALESCE(mode, 'workroom'), COALESCE(task_defaults, '{}') FROM rooms WHERE id = ?`, id).Scan(&mode, &defaults)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrRoomNotFound
	}
	if mode == "" {
		mode = RoomModeWorkroom
	}
	if defaults == "" {
		defaults = "{}"
	}
	return mode, defaults, err
}

func (db *DB) RoomMemoText(roomID string) (string, error) {
	var text string
	err := db.QueryRow(`SELECT COALESCE((SELECT text FROM room_memos WHERE room_id = r.id), '') FROM rooms r WHERE r.id = ?`, roomID).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRoomNotFound
	}
	return text, err
}

func (db *DB) SetSessionTaskID(sessionID, taskID string) error {
	_, err := db.Exec(`UPDATE sessions SET task_id = ? WHERE id = ?`, taskID, sessionID)
	return err
}

func (db *DB) SessionTaskID(sessionID string) (string, error) {
	var taskID string
	err := db.QueryRow(`SELECT COALESCE(task_id, '') FROM sessions WHERE id = ?`, sessionID).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", sql.ErrNoRows
	}
	return taskID, err
}

func (db *DB) TaskSessionIDs() (map[string]struct{}, error) {
	rows, err := db.Query(`SELECT id FROM sessions WHERE COALESCE(task_id, '') != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}

// TaskRoomManagerIDs 是目前擔任任務空間 pm 的會話。即時查成員表，不另存旗標。
func (db *DB) TaskRoomManagerIDs() (map[string]struct{}, error) {
	rows, err := db.Query(`SELECT rm.session_id FROM room_members rm
		JOIN rooms r ON r.id = rm.room_id
		WHERE rm.role = ? AND COALESCE(r.mode, 'workroom') = ?`, RoomRolePM, RoomModeTasks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}

func (db *DB) NextTaskSessionName(roomID, agentType string) (string, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE room_id = ? AND agent_type = ?`, roomID, agentType).Scan(&n)
	if err != nil {
		return "", err
	}
	if agentType == "" {
		agentType = "claude"
	}
	return fmt.Sprintf("%s %d", agentType, n+1), nil
}

func (db *DB) CreateTask(t Task) (*Task, error) {
	if t.ID == "" {
		t.ID = uuid.New().String()
	}
	if t.Phase == "" {
		t.Phase = "queued"
	}
	if t.Revision <= 0 {
		t.Revision = 1
	}
	if t.CreatedBy == "" {
		t.CreatedBy = TaskCreatedByUser
	}
	if t.AgentType == "" {
		t.AgentType = "claude"
	}
	if t.PermissionMode == "" {
		t.PermissionMode = "default"
	}
	parallel := 0
	if t.ParallelOK {
		parallel = 1
	}
	_, err := db.Exec(`INSERT INTO tasks (
		id, room_id, parent_id, session_id, title, goal, user_text, agent_type, model, effort,
		permission_mode, work_dir, branch, parallel_ok, phase, result_text, result_at, revision, created_by
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.RoomID, t.ParentID, t.SessionID, t.Title, t.Goal, t.UserText, t.AgentType, t.Model, t.Effort,
		t.PermissionMode, t.WorkDir, t.Branch, parallel, t.Phase, t.ResultText, t.ResultAt, t.Revision, t.CreatedBy)
	if err != nil {
		return nil, err
	}
	return db.GetTask(t.ID)
}

func (db *DB) GetTask(id string) (*Task, error) {
	row := db.QueryRow(taskSelect+` WHERE id = ?`, id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	return t, err
}

func (db *DB) GetTaskBySession(sessionID string) (*Task, error) {
	row := db.QueryRow(taskSelect+` WHERE session_id = ?`, sessionID)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	return t, err
}

func (db *DB) ListRoomTasks(roomID string) ([]*Task, error) {
	rows, err := db.Query(taskSelect+` WHERE room_id = ? ORDER BY created_at ASC, rowid ASC`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTasks(rows)
}

func (db *DB) ListTasksByPhase(phase string) ([]*Task, error) {
	rows, err := db.Query(taskSelect+` WHERE phase = ? ORDER BY created_at ASC, rowid ASC`, phase)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTasks(rows)
}

func (db *DB) ListAllTasks() ([]*Task, error) {
	rows, err := db.Query(taskSelect + ` ORDER BY created_at ASC, rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTasks(rows)
}

// UpdateTaskPhaseCAS 在 revision 相符時改 phase，成功後 revision +1。
func (db *DB) UpdateTaskPhaseCAS(id string, revision int, phase string) (*Task, error) {
	res, err := db.Exec(`UPDATE tasks SET phase = ?, revision = revision + 1, updated_at = datetime('now')
		WHERE id = ? AND revision = ?`, phase, id, revision)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if _, err := db.GetTask(id); err != nil {
			return nil, err
		}
		return nil, ErrTaskRevision
	}
	return db.GetTask(id)
}

// SetTaskPhase 由排程器改 phase，不比對前端 revision，但仍把 revision +1。
func (db *DB) SetTaskPhase(id, phase string) (*Task, error) {
	res, err := db.Exec(`UPDATE tasks SET phase = ?, revision = revision + 1, updated_at = datetime('now') WHERE id = ?`, phase, id)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrTaskNotFound
	}
	return db.GetTask(id)
}

// StartQueuedTask 只把仍在排隊的任務改成 active。沒改到表示使用者已停止或狀態已變。
func (db *DB) StartQueuedTask(id string) (*Task, bool, error) {
	res, err := db.Exec(`UPDATE tasks SET phase = ?, revision = revision + 1, updated_at = datetime('now')
		WHERE id = ? AND phase = ?`, "active", id, "queued")
	if err != nil {
		return nil, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if n == 0 {
		return nil, false, nil
	}
	task, err := db.GetTask(id)
	return task, true, err
}

// StopQueuedTask 只把仍在排隊的任務改成 stopped。沒改到表示排程已啟動或狀態已變。
func (db *DB) StopQueuedTask(id string) (*Task, bool, error) {
	res, err := db.Exec(`UPDATE tasks SET phase = ?, revision = revision + 1, updated_at = datetime('now')
		WHERE id = ? AND phase = ?`, "stopped", id, "queued")
	if err != nil {
		return nil, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if n == 0 {
		return nil, false, nil
	}
	task, err := db.GetTask(id)
	return task, true, err
}

// RequeueActiveTask 在啟動失敗時把仍是 active 的任務退回 queued，避免空佔資料夾。
func (db *DB) RequeueActiveTask(id string) error {
	_, err := db.Exec(`UPDATE tasks SET phase = ?, revision = revision + 1, updated_at = datetime('now')
		WHERE id = ? AND phase = ?`, "queued", id, "active")
	return err
}

func (db *DB) SaveTaskResult(id, text string) error {
	_, err := db.Exec(`UPDATE tasks SET result_text = ?, result_at = datetime('now'), reported = 0, revision = revision + 1, updated_at = datetime('now')
		WHERE id = ? AND phase = ?`, text, id, "active")
	return err
}

// ListUnreportedTaskResults 找出已有結論、尚未送回總管的任務。
func (db *DB) ListUnreportedTaskResults() ([]*Task, error) {
	rows, err := db.Query(taskSelect + ` WHERE reported = 0 AND trim(result_text) != '' ORDER BY result_at ASC, created_at ASC, rowid ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTasks(rows)
}

// ListTaskRoomIDs 列出任務空間，啟動時用來補上總管。
func (db *DB) ListTaskRoomIDs() ([]string, error) {
	rows, err := db.Query(`SELECT id FROM rooms WHERE COALESCE(mode, 'workroom') = ? ORDER BY created_at ASC, id ASC`, RoomModeTasks)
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

// TaskManagersToWake 找出已排入任務回報、會話閒置、可以喚醒的總管。
func (db *DB) TaskManagersToWake() ([]string, error) {
	rows, err := db.Query(`SELECT DISTINCT s.id FROM sessions s JOIN queued_messages q ON q.session_id = s.id
 WHERE s.status = 'idle' AND s.queue_paused = 0 AND s.shell_pending = '' AND s.pending_denials = ''
 AND q.author LIKE ? AND EXISTS(SELECT 1 FROM rooms WHERE ? || rooms.id = q.author)`, TaskReportAuthorPref+"%", TaskReportAuthorPref)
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

// ClearTaskResult 清掉舊結論，重新排隊後畫面才不會直接顯示「有結果」。
func (db *DB) ClearTaskResult(id string) error {
	_, err := db.Exec(`UPDATE tasks SET result_text = '', result_at = '', revision = revision + 1, updated_at = datetime('now') WHERE id = ?`, id)
	return err
}

func (db *DB) AddTaskMember(taskID, sessionID, agentType, model string) error {
	_, err := db.Exec(`INSERT INTO task_members (task_id, session_id, agent_type, model) VALUES (?, ?, ?, ?)`,
		taskID, sessionID, agentType, model)
	return err
}

func (db *DB) MarkTaskMembersLeft(taskID string) error {
	_, err := db.Exec(`UPDATE task_members SET left_at = datetime('now') WHERE task_id = ? AND left_at = ''`, taskID)
	return err
}

func (db *DB) RejoinTaskMembers(taskID string) error {
	_, err := db.Exec(`UPDATE task_members SET left_at = '' WHERE task_id = ?`, taskID)
	return err
}

func (db *DB) ListTaskMembers(taskID string) ([]TaskMember, error) {
	rows, err := db.Query(`SELECT task_id, session_id, agent_type, model, joined_at, left_at
		FROM task_members WHERE task_id = ? ORDER BY joined_at ASC, session_id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaskMember{}
	for rows.Next() {
		var m TaskMember
		if err := rows.Scan(&m.TaskID, &m.SessionID, &m.AgentType, &m.Model, &m.JoinedAt, &m.LeftAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (db *DB) LatestAssistantText(sessionID string) (string, error) {
	var resultText, content string
	err := db.QueryRow(`SELECT COALESCE(result_text, ''), COALESCE(content, '') FROM messages
		WHERE session_id = ? AND role NOT IN ('user', ?) AND status != 'pending'
		AND (TRIM(COALESCE(result_text, '')) != '' OR TRIM(COALESCE(content, '')) != '')
		ORDER BY id DESC LIMIT 1`, sessionID, RoleShell).Scan(&resultText, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(resultText) != "" {
		return resultText, nil
	}
	return content, nil
}

func (db *DB) SessionHasUserMessage(sessionID string) (bool, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM messages WHERE session_id = ? AND role = 'user'`, sessionID).Scan(&n)
	return n > 0, err
}

func (db *DB) DeleteRoomTasks(roomID string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT session_id FROM tasks WHERE room_id = ? AND session_id != ''`, roomID)
	if err != nil {
		return err
	}
	var sessionIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		sessionIDs = append(sessionIDs, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM task_members WHERE task_id IN (SELECT id FROM tasks WHERE room_id = ?)`, roomID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM tasks WHERE room_id = ?`, roomID); err != nil {
		return err
	}
	for _, id := range sessionIDs {
		if err := deleteSessionRows(tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const taskSelect = `SELECT id, room_id, parent_id, session_id, title, goal, user_text, agent_type, model, effort,
	permission_mode, work_dir, branch, parallel_ok, phase, result_text, result_at, revision, created_by, created_at, updated_at,
	COALESCE(reported, 0)
	FROM tasks`

func scanTask(s scanner) (*Task, error) {
	var t Task
	var parallel, reported int
	err := s.Scan(&t.ID, &t.RoomID, &t.ParentID, &t.SessionID, &t.Title, &t.Goal, &t.UserText, &t.AgentType, &t.Model, &t.Effort,
		&t.PermissionMode, &t.WorkDir, &t.Branch, &parallel, &t.Phase, &t.ResultText, &t.ResultAt, &t.Revision, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt, &reported)
	if err != nil {
		return nil, err
	}
	t.ParallelOK = parallel != 0
	t.Reported = reported != 0
	return &t, nil
}

func scanTasks(rows *sql.Rows) ([]*Task, error) {
	out := []*Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
