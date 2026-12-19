package db

import (
	"context"
	"errors"
	"strings"
)

// ErrLaunchBusy 表示會話正在執行或有待處理的請求，不能切換啟動設定。
var ErrLaunchBusy = errors.New("會話正在執行或有待處理的請求，請等這一回合結束後再切換")

// ChangeIdleLaunch 在會話閒置時改帳號、工作目錄與 CLI 對話 id。
// 以 previous 的值重驗，避免跟回合或其他裝置的切換競爭；佇列裡的訊息不擋，之後會用新設定送出。
// handoff 為 true 表示對話紀錄沒帶過去，下一輪要附上最近的對話摘錄。
func (db *DB) ChangeIdleLaunch(ctx context.Context, previous *Session, profile, workDir, agentSessionID string, handoff bool) error {
	workDir = strings.TrimSpace(workDir)
	if err := db.AddWorkDir(workDir); err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `UPDATE sessions SET agent_profile = ?, work_dir = ?, agent_session_id = ?, launch_handoff = ?, last_active = datetime('now')
 WHERE id = ? AND agent_profile = ? AND work_dir = ? AND COALESCE(agent_session_id,'') = ? AND codex_cleanup_pending = 0
 AND status = 'idle' AND COALESCE(shell_pending,'') = '' AND COALESCE(pending_denials,'') = ''`,
		profile, workDir, agentSessionID, handoff || (previous.LaunchHandoff && agentSessionID == ""),
		previous.ID, previous.AgentProfile, previous.WorkDir, previous.AgentSessionID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLaunchBusy
	}
	return nil
}

// RecentConversation 回傳最近的使用者與 agent 訊息（舊到新），給切換後重開的第一輪當摘錄。
func (db *DB) RecentConversation(sessionID string, limit int) ([]*Message, error) {
	msgs, err := db.ListMessagesQuery(MessageQuery{SessionID: sessionID, Limit: limit * 3, IncludeResult: true})
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, limit)
	for i := len(msgs) - 1; i >= 0 && len(out) < limit; i-- {
		m := msgs[i]
		if (m.Role == "user" || m.Role == "claude") && m.Status == MessageStatusDone && strings.TrimSpace(m.Content) != "" {
			out = append(out, m)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
