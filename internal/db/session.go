package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

const (
	CodexModeExec      = "exec"
	CodexModeQuestions = "questions"
)

var (
	ErrCodexQuestionsSource = errors.New("Codex Plan 問答只接受擁有者直接送出的訊息")
	ErrInvalidCodexMode     = errors.New("無效的 Codex 模式，只支援 exec 或 questions")
	ErrCodexModeUnsupported = errors.New("只有 Codex 會話支援設定 codex_mode")
)

func ValidCodexMode(mode string) bool {
	return mode == CodexModeExec || mode == CodexModeQuestions
}

// Session-level status for sidebar badges and background tasks.
const (
	SessionStatusIdle                 = "idle"
	SessionStatusRunning              = "running"
	SessionStatusAwaitingConfirm      = "awaiting_confirm"
	SessionStatusAwaitingInput        = "awaiting_input"
	SessionStatusAwaitingShellConfirm = "awaiting_shell_confirm"
)

type Session struct {
	ID             string `json:"id"`
	AgentType      string `json:"agent_type"`
	AgentSessionID string `json:"agent_session_id"`
	// AgentProfile 是會話用的 agent 帳號名稱；空字串＝伺服器自己的環境。
	AgentProfile string `json:"agent_profile"`
	// LaunchHandoff：舊版切換帳號時沒能帶著 CLI 對話紀錄過去，下一輪要附上最近的對話摘錄。
	LaunchHandoff     bool              `json:"-"`
	Name              string            `json:"name"`
	Description       string            `json:"description"`
	SystemInstruction string            `json:"system_instruction"`
	GlobalInstruction GlobalInstruction `json:"-"`
	WorkDir           string            `json:"work_dir"`
	// GitBranch 非 DB 欄位，僅於 API 序列化時由後端填入（目前分支名稱）。
	GitBranch      string   `json:"git_branch,omitempty"`
	PermissionMode string   `json:"permission_mode"`
	AllowedTools   []string `json:"allowed_tools"`
	PendingDenials string   `json:"pending_denials"`
	LastActive     string   `json:"last_active"`
	Status         string   `json:"status"`
	// CliExtraArgs: optional argv list, stored as JSON in cli_extra_args.
	CliExtraArgs []string `json:"cli_extra_args"`
	// InputMode：agent（AI 對話）或 shell（本機指令）。
	InputMode string `json:"input_mode"`
	// CodexMode：Codex 會話執行模式（exec 或 questions）；其餘會話預設為 exec。
	CodexMode string `json:"codex_mode"`
	// Persist the requirement for exit proof before the app-server can start.
	CodexCleanupPending bool `json:"-"`
	// ShellPending 為待確認的 shell 指令 JSON（見 docs/shell-allowlist-schema.md）；空字串表示無。
	ShellPending string `json:"shell_pending,omitempty"`
	// ActiveModel 為此 session 最後已知的 model 顯示名稱。
	ActiveModel string `json:"active_model,omitempty"`
	// ActiveModelSource 對應 internal/model.Source 字串。
	ActiveModelSource string `json:"active_model_source,omitempty"`
	ActiveModelAt     string `json:"active_model_at,omitempty"`
	// Model/Effort 為使用者要求值（空字串＝不指定，交給 CLI 用預設）。
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// DisguiseAgent 為 Telegram 會話的偽裝外觀（例如 claude、cursor、antigravity；空字串＝無偽裝）。
	DisguiseAgent string `json:"disguise_agent,omitempty"`
	// LastReadAt 記錄最後一次已讀操作的時間；實際未讀依 messages.is_read 判斷。
	LastReadAt string `json:"last_read_at"`
	// UnreadCount 為已完成但尚未確認已讀的非 user 訊息數量。
	UnreadCount int `json:"unread_count"`
	// LastErrorText／LastErrorAt：最近一次 run 失敗的原始錯誤文字與時間（UTC，SQLite 格式）；下一輪成功時清空。
	LastErrorText string `json:"last_error,omitempty"`
	LastErrorAt   string `json:"last_error_at,omitempty"`
	// Pinned 為側欄釘選旗標；前端據此將 session 置頂分組。
	Pinned bool `json:"pinned"`
	// CategoryID 是此工作目錄內的單層分類；nil 表示未分類。訪客投影不帶這個欄位。
	CategoryID *string `json:"category_id"`
	// ManualUnread 是獨立於訊息收據的待回看標記。false 也要出現在 owner JSON。
	ManualUnread bool `json:"manual_unread"`
	// ManualUnreadRevision 由伺服器在每次成功標記時加 1。客戶端不能指定。
	ManualUnreadRevision int `json:"manual_unread_revision"`
	// ReadMessageIDs 是這次查詢裡已完成、尚未確認的訊息 ID。不落庫。
	ReadMessageIDs []int64 `json:"read_message_ids"`
	// AttentionPreview 非 DB 欄位，列表 API 對等你處理的會話填入一小段內容。
	AttentionPreview string `json:"attention_preview,omitempty"`
}

func (db *DB) CreateSession(name, description, workDir, permissionMode, agentType string, cliExtraArgs []string, inputMode string, disguiseAgent ...string) (*Session, error) {
	disguise := ""
	if len(disguiseAgent) > 0 {
		disguise = disguiseAgent[0]
	}
	return db.CreateSessionWithInstruction(name, description, workDir, permissionMode, agentType, cliExtraArgs, inputMode, disguise, "")
}

// CreateSessionWithInstruction stores creation-only instructions in the same insert as the session.
func (db *DB) CreateSessionWithInstruction(name, description, workDir, permissionMode, agentType string, cliExtraArgs []string, inputMode, disguiseAgent, instruction string) (*Session, error) {
	return db.CreateSessionWithInstructions(name, description, workDir, permissionMode, agentType, cliExtraArgs, inputMode, disguiseAgent, instruction, GlobalInstruction{})
}

func (db *DB) CreateSessionWithInstructions(name, description, workDir, permissionMode, agentType string, cliExtraArgs []string, inputMode, disguiseAgent, instruction string, global GlobalInstruction) (*Session, error) {
	return db.CreateSessionRecord(Session{
		Name: name, Description: description, WorkDir: workDir, PermissionMode: permissionMode,
		AgentType: agentType, CliExtraArgs: cliExtraArgs, InputMode: inputMode, DisguiseAgent: disguiseAgent,
		SystemInstruction: instruction, GlobalInstruction: global,
	})
}

func (db *DB) CreateSessionRecord(s Session) (*Session, error) {
	id := uuid.New().String()
	workDir := strings.TrimSpace(s.WorkDir)
	permissionMode := s.PermissionMode
	if permissionMode == "" {
		permissionMode = "default"
	}
	agentType := s.AgentType
	if agentType == "" {
		agentType = "claude"
	}
	inputMode := s.InputMode
	if inputMode == "" {
		inputMode = "agent"
	}
	if inputMode != "agent" && inputMode != "shell" {
		inputMode = "agent"
	}
	codexMode := s.CodexMode
	if codexMode == "" {
		codexMode = CodexModeExec
	} else {
		if agentType != "codex" {
			return nil, ErrCodexModeUnsupported
		}
		if !ValidCodexMode(codexMode) {
			return nil, ErrInvalidCodexMode
		}
	}
	if err := db.AddWorkDir(workDir); err != nil {
		return nil, err
	}
	extraJSON := "[]"
	if len(s.CliExtraArgs) > 0 {
		b, err := json.Marshal(s.CliExtraArgs)
		if err != nil {
			return nil, err
		}
		extraJSON = string(b)
	}
	disguise := strings.TrimSpace(s.DisguiseAgent)
	_, err := db.Exec(
		`INSERT INTO sessions (id, name, description, work_dir, permission_mode, agent_type, agent_profile, cli_extra_args, input_mode, codex_mode, disguise_agent, system_instruction, global_instruction_text, global_instruction_mode, last_read_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))`,
		id, s.Name, s.Description, workDir, permissionMode, agentType, strings.TrimSpace(s.AgentProfile), extraJSON, inputMode, codexMode, disguise, strings.TrimSpace(s.SystemInstruction), s.GlobalInstruction.Text, s.GlobalInstruction.Mode,
	)
	if err != nil {
		return nil, err
	}
	return db.GetSession(id)
}

func (db *DB) GetSession(id string) (*Session, error) {
	row := db.QueryRow(
		`SELECT s.id, s.agent_type, s.agent_session_id, s.agent_profile, s.name, s.description, s.work_dir, s.permission_mode, s.allowed_tools, s.pending_denials, s.last_active, s.status, s.cli_extra_args, s.input_mode, s.codex_mode, s.codex_cleanup_pending, s.launch_handoff, s.shell_pending, s.active_model, s.active_model_source, s.active_model_at, s.model, s.effort, s.last_read_at, s.disguise_agent, s.last_error_text, s.last_error_at, s.pinned, s.system_instruction,
		       s.global_instruction_text, s.global_instruction_mode, s.category_id, s.manual_unread, s.manual_unread_revision,
		       COALESCE((SELECT json_group_array(m.id ORDER BY m.id) FROM messages m WHERE m.session_id = s.id AND m.is_read = 0 AND m.status != 'pending' AND m.role != 'user' AND s.agent_type != 'telegram'), '[]'),
		       (SELECT COUNT(*) FROM messages m WHERE m.session_id = s.id AND m.is_read = 0 AND m.status != 'pending' AND m.role != 'user' AND s.agent_type != 'telegram') AS unread_count
		 FROM sessions s WHERE s.id = ?`, id,
	)
	return scanSession(row)
}

func (db *DB) ListSessions() ([]*Session, error) {
	rows, err := db.Query(
		`SELECT s.id, s.agent_type, s.agent_session_id, s.agent_profile, s.name, s.description, s.work_dir, s.permission_mode, s.allowed_tools, s.pending_denials, s.last_active, s.status, s.cli_extra_args, s.input_mode, s.codex_mode, s.codex_cleanup_pending, s.launch_handoff, s.shell_pending, s.active_model, s.active_model_source, s.active_model_at, s.model, s.effort, s.last_read_at, s.disguise_agent, s.last_error_text, s.last_error_at, s.pinned, s.system_instruction,
		       s.global_instruction_text, s.global_instruction_mode, s.category_id, s.manual_unread, s.manual_unread_revision,
		       COALESCE((SELECT json_group_array(m.id ORDER BY m.id) FROM messages m WHERE m.session_id = s.id AND m.is_read = 0 AND m.status != 'pending' AND m.role != 'user' AND s.agent_type != 'telegram'), '[]'),
		       (SELECT COUNT(*) FROM messages m WHERE m.session_id = s.id AND m.is_read = 0 AND m.status != 'pending' AND m.role != 'user' AND s.agent_type != 'telegram') AS unread_count
		 FROM sessions s ORDER BY s.last_active DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []*Session
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

func (db *DB) DeleteSession(id string) error {
	return db.deleteSession(id, "", "", nil)
}

func (db *DB) UpdateSessionName(id, name string) error {
	_, err := db.Exec(
		`UPDATE sessions SET name = ?, last_active = datetime('now') WHERE id = ?`,
		name, id,
	)
	return err
}

// SetSessionPinned 設定側欄釘選。只動 pinned，不動 last_active——釘選不是新活動，
// 否則會讓排序與其他裝置的未讀判斷失真（同 MarkSessionRead）。
func (db *DB) SetSessionPinned(id string, pinned bool) error {
	_, err := db.Exec(`UPDATE sessions SET pinned = ? WHERE id = ?`, pinned, id)
	return err
}

// MarkSessionRead confirms completed messages only. IDs bound browser receipts to loaded results.
// Omitting IDs explicitly marks every completed message in the session read.
func (db *DB) MarkSessionRead(id string, messageIDs ...int64) error {
	return db.markMessagesRead(id, messageIDs)
}

// MarkAllSessionsRead 一次把所有 session 標記已讀（Read All 按鈕）。
// 只確認已完成的訊息，不動 last_active，也不預先確認仍在執行的回覆。
func (db *DB) MarkAllSessionsRead() error {
	return db.markMessagesRead("", nil)
}

func (db *DB) markMessagesRead(sessionID string, messageIDs []int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sessionWhere, messageWhere := "", " WHERE status != 'pending' AND role != 'user'"
	var args []any
	if sessionID != "" {
		sessionWhere = " WHERE id = ?"
		messageWhere += " AND session_id = ?"
		args = append(args, sessionID)
	}
	if _, err := tx.Exec(`UPDATE sessions SET last_read_at = datetime('now')`+sessionWhere, args...); err != nil {
		return err
	}
	if len(messageIDs) > 0 {
		messageWhere += " AND id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(messageIDs)), ",") + ")"
		for _, id := range messageIDs {
			args = append(args, id)
		}
	}
	if _, err := tx.Exec(`UPDATE messages SET is_read = 1`+messageWhere, args...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if db.OnSessionChange != nil {
		db.OnSessionChange()
	}
	return nil
}

// UpdateSessionCliExtraArgs replaces the whole custom CLI argv JSON array.
func (db *DB) UpdateSessionCliExtraArgs(id string, cliExtraArgs []string) error {
	b, err := json.Marshal(cliExtraArgs)
	if err != nil {
		return err
	}
	_, err = db.Exec(
		`UPDATE sessions SET cli_extra_args = ?, last_active = datetime('now') WHERE id = ?`,
		string(b), id,
	)
	return err
}

// UpdateAgentSessionID stores the native tool session id (e.g. Claude session_id).
func (db *DB) UpdateAgentSessionID(id, agentSessionID string) error {
	_, err := db.Exec(
		`UPDATE sessions SET agent_session_id = ?, launch_handoff = CASE WHEN ? != '' THEN 0 ELSE launch_handoff END, last_active = datetime('now') WHERE id = ?`,
		agentSessionID, agentSessionID, id,
	)
	return err
}

func (db *DB) UpdatePermissionMode(id, mode string) error {
	_, err := db.Exec(
		`UPDATE sessions SET permission_mode = ?, last_active = datetime('now') WHERE id = ?`,
		mode, id,
	)
	return err
}

func (db *DB) UpdatePendingDenials(id, denials string) error {
	_, err := db.Exec(
		`UPDATE sessions SET pending_denials = ? WHERE id = ?`,
		denials, id,
	)
	return err
}

// ClaimPendingDenials 原子地「認領」待授權請求：pending_denials 非空才清空並回傳 true。
// 多人（擁有者與訪客）同時回應授權時，只有第一個會拿到 true，其餘視為已被處理。
func (db *DB) ClaimPendingDenials(id string) (bool, error) {
	res, err := db.Exec(`UPDATE sessions SET pending_denials = '' WHERE id = ? AND pending_denials != ''`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (db *DB) UpdateAllowedTools(id string, tools []string) error {
	_, err := db.Exec(
		`UPDATE sessions SET allowed_tools = ?, last_active = datetime('now') WHERE id = ?`,
		strings.Join(tools, ","), id,
	)
	return err
}

func (db *DB) TouchSession(id string) error {
	_, err := db.Exec(`UPDATE sessions SET last_active = datetime('now') WHERE id = ?`, id)
	return err
}

// ResetRunningSessions sets status=running sessions back to idle on server start.
// awaiting_confirm without pending_denials (kiroacp mid-turn approval) is reset too:
// its approval channel lived in memory and is gone after a restart.
func (db *DB) ResetRunningSessions() error {
	_, err := db.Exec(
		`UPDATE sessions SET status = ?, queue_paused = 1,
		last_error_text = CASE WHEN last_error_text = '' THEN '程式重啟，上一個任務已中斷；請確認結果後再重試' ELSE last_error_text END,
		last_error_at = CASE WHEN last_error_text = '' THEN datetime('now') ELSE last_error_at END
		WHERE status IN (?, ?) OR (status = ? AND pending_denials = '')`,
		SessionStatusIdle, SessionStatusRunning, SessionStatusAwaitingInput, SessionStatusAwaitingConfirm,
	)
	return err
}

// UpdateShellPending 更新待確認的 shell 指令 JSON；空字串表示清除。
func (db *DB) UpdateShellPending(id, pendingJSON string) error {
	_, err := db.Exec(
		`UPDATE sessions SET shell_pending = ? WHERE id = ?`,
		pendingJSON, id,
	)
	return err
}

// TakeShellPending 在 shell_pending 仍等於 expected 時清掉它。
// 兩個連線同時允許或拒絕同一筆待確認時，只有第一個會拿到 true。
func (db *DB) TakeShellPending(id, expected string) (bool, error) {
	if strings.TrimSpace(expected) == "" {
		return false, nil
	}
	res, err := db.Exec(
		`UPDATE sessions SET shell_pending = '' WHERE id = ? AND shell_pending = ?`,
		id, expected,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// UpdateSessionStatus 更新背景任務／授權狀態（idle | running | awaiting_confirm | awaiting_shell_confirm）。
func (db *DB) UpdateSessionStatus(id, status string) error {
	_, err := db.Exec(
		`UPDATE sessions SET status = ?, last_active = datetime('now') WHERE id = ?`,
		status, id,
	)
	if err == nil && db.OnSessionChange != nil {
		db.OnSessionChange()
	}
	return err
}

// UpdateSessionActiveModel 寫入 session 最後已知的 model。
func (db *DB) UpdateSessionActiveModel(id, modelName, source string) error {
	_, err := db.Exec(
		`UPDATE sessions SET active_model = ?, active_model_source = ?, active_model_at = datetime('now'), last_active = datetime('now') WHERE id = ?`,
		modelName, source, id,
	)
	return err
}

// UpdateModel 更新 session 要求的 model（空字串＝不指定）。
// 換了 model 就清掉 active_model：那是 CLI 對上一個選擇的回報，留著會讓畫面顯示舊的。
func (db *DB) UpdateModel(id, model string) error {
	_, err := db.Exec(
		`UPDATE sessions SET active_model = CASE WHEN model = ? THEN active_model ELSE '' END, model = ?, last_active = datetime('now') WHERE id = ?`,
		model, model, id,
	)
	return err
}

// UpdateEffort 更新 session 要求的 effort（空字串＝不指定）。
func (db *DB) UpdateEffort(id, effort string) error {
	_, err := db.Exec(
		`UPDATE sessions SET effort = ?, last_active = datetime('now') WHERE id = ?`,
		effort, id,
	)
	return err
}

// UpdateSessionInputMode sets input_mode to agent or shell.
func (db *DB) UpdateSessionInputMode(id, mode string) error {
	if mode != "agent" && mode != "shell" {
		mode = "agent"
	}
	_, err := db.Exec(
		`UPDATE sessions SET input_mode = ?, last_active = datetime('now') WHERE id = ?`,
		mode, id,
	)
	return err
}

// UpdateCodexMode 更新 Codex 會話的互動模式（exec 或 questions），不改變 thread 與其他設定。
func (db *DB) UpdateCodexMode(id, mode string) error {
	if !ValidCodexMode(mode) {
		return ErrInvalidCodexMode
	}
	res, err := db.Exec(`UPDATE sessions SET codex_mode = ? WHERE id = ? AND agent_type = 'codex'`, mode, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var agentType string
		if err := db.QueryRow(`SELECT agent_type FROM sessions WHERE id = ?`, id).Scan(&agentType); err != nil {
			return err
		}
		return ErrCodexModeUnsupported
	}
	return nil
}

func requireExecForAutomatedInput(tx *sql.Tx, sessionID string) error {
	var questions bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sessions WHERE id=? AND agent_type='codex' AND codex_mode='questions')`, sessionID).Scan(&questions); err != nil {
		return err
	}
	if questions {
		return ErrCodexQuestionsSource
	}
	return nil
}

// SetCodexCleanupPending claims a Plan app-server lifecycle before launch and
// releases it only after the runner confirms cleanup.
func (db *DB) SetCodexCleanupPending(id string, pending bool) error {
	res, err := db.Exec(`UPDATE sessions SET codex_cleanup_pending=?
 WHERE id=? AND agent_type='codex' AND codex_mode='questions' AND codex_cleanup_pending=?`, pending, id, !pending)
	return roomChange(res, err, errors.New("無法更新 Codex 程序收尾狀態"))
}

// ChangeIdleCodexMode 重驗資料庫內的執行緒及佇列，避免與工作室寫入競爭。
func (db *DB) ChangeIdleCodexMode(ctx context.Context, previous *Session, mode string) error {
	if !ValidCodexMode(mode) {
		return ErrInvalidCodexMode
	}
	res, err := db.ExecContext(ctx, `UPDATE sessions SET codex_mode = ?
 WHERE id=? AND agent_type='codex' AND codex_mode=? AND COALESCE(agent_session_id,'')=? AND codex_cleanup_pending=0
 AND status='idle' AND COALESCE(shell_pending,'')='' AND COALESCE(pending_denials,'')=''
 AND NOT EXISTS (SELECT 1 FROM queued_messages WHERE session_id=sessions.id)`,
		mode, previous.ID, previous.CodexMode, previous.AgentSessionID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("Codex 會話或佇列已變更")
	}
	return nil
}

type scanner interface {
	Scan(...any) error
}

func scanSession(s scanner) (*Session, error) {
	var sess Session
	var allowedTools string
	var extraJSON string
	var categoryID sql.NullString
	var unreadIDs sql.NullString
	err := s.Scan(
		&sess.ID, &sess.AgentType, &sess.AgentSessionID, &sess.AgentProfile, &sess.Name, &sess.Description,
		&sess.WorkDir, &sess.PermissionMode, &allowedTools, &sess.PendingDenials, &sess.LastActive, &sess.Status, &extraJSON, &sess.InputMode, &sess.CodexMode, &sess.CodexCleanupPending, &sess.LaunchHandoff, &sess.ShellPending,
		&sess.ActiveModel, &sess.ActiveModelSource, &sess.ActiveModelAt, &sess.Model, &sess.Effort, &sess.LastReadAt, &sess.DisguiseAgent, &sess.LastErrorText, &sess.LastErrorAt, &sess.Pinned, &sess.SystemInstruction,
		&sess.GlobalInstruction.Text, &sess.GlobalInstruction.Mode, &categoryID, &sess.ManualUnread, &sess.ManualUnreadRevision, &unreadIDs, &sess.UnreadCount,
	)
	if err != nil {
		return nil, err
	}
	if allowedTools != "" {
		sess.AllowedTools = strings.Split(allowedTools, ",")
	} else {
		sess.AllowedTools = []string{}
	}
	if extraJSON != "" && extraJSON != "[]" {
		_ = json.Unmarshal([]byte(extraJSON), &sess.CliExtraArgs)
	}
	if sess.CliExtraArgs == nil {
		sess.CliExtraArgs = []string{}
	}
	if sess.AgentType == "" {
		sess.AgentType = "claude"
	}
	if sess.Status == "" {
		sess.Status = SessionStatusIdle
	}
	if sess.InputMode == "" {
		sess.InputMode = "agent"
	}
	if sess.CodexMode == "" {
		sess.CodexMode = CodexModeExec
	}
	if categoryID.Valid {
		id := categoryID.String
		sess.CategoryID = &id
	}
	sess.ReadMessageIDs = []int64{}
	if unreadIDs.Valid && unreadIDs.String != "" && unreadIDs.String != "null" {
		if err := json.Unmarshal([]byte(unreadIDs.String), &sess.ReadMessageIDs); err != nil {
			return nil, err
		}
	}
	if sess.ReadMessageIDs == nil {
		sess.ReadMessageIDs = []int64{}
	}
	return &sess, nil
}

// TouchSessionLastActive 更新 session 的 last_active 時間為當前時間。
func (db *DB) TouchSessionLastActive(id string) error {
	_, err := db.Exec(`UPDATE sessions SET last_active = datetime('now') WHERE id = ?`, id)
	return err
}

// maxLastErrorRunes 為 last_error_text 的字元上限；額度類錯誤通常只有數百字元，4000 留足餘裕又避免巨量輸出塞滿資料庫。
const maxLastErrorRunes = 4000

// SetSessionLastError 記錄 session 最近一次 run 失敗的錯誤全文與時間，覆寫舊值。
func (db *DB) SetSessionLastError(id, text string) error {
	if r := []rune(text); len(r) > maxLastErrorRunes {
		text = string(r[:maxLastErrorRunes])
	}
	_, err := db.Exec(`UPDATE sessions SET last_error_text = ?, last_error_at = datetime('now') WHERE id = ?`, text, id)
	return err
}

// ClearSessionLastError 在 session 成功跑完一輪後清掉失敗紀錄。
func (db *DB) ClearSessionLastError(id string) error {
	_, err := db.Exec(`UPDATE sessions SET last_error_text = '', last_error_at = '' WHERE id = ?`, id)
	return err
}
