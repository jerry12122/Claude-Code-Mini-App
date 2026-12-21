package ws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// 切換既有會話的「啟動設定」：帳號與工作目錄。下一回合開始生效。
// 有 CLI 對話時預設把紀錄複製到新帳號／新目錄（carry），失敗或使用者選不帶時改成重開，
// 下一輪附上最近的對話摘錄。執行中、等授權、等回答時不能切。

const launchExcerptMessages = 12
const launchExcerptRunes = 1500

func launchAgentLabel(agentType, profile string) string {
	if profile == "" {
		return "伺服器預設登入"
	}
	defs, _ := ListAccountDefs()
	if d, ok := agent.FindAccountDef(defs, agentType, profile); ok && d.Label != "" {
		return d.Label
	}
	return profile
}

// LaunchRequest 是切換啟動設定的請求；Profile、WorkDir 空字串代表不變。
// Profile 為 agent.ServerAccountName 時改用伺服器預設登入。
type LaunchRequest struct {
	Profile string
	WorkDir string
	Carry   bool
}

// LaunchResult 回報切換結果。Carried 為 true 表示 CLI 對話紀錄已帶過去。
type LaunchResult struct {
	Profile string `json:"agent_profile"`
	WorkDir string `json:"work_dir"`
	Changed bool   `json:"changed"`
	Carried bool   `json:"carried"`
	Fresh   bool   `json:"fresh"`
}

// LaunchError 帶 HTTP 狀態可對應的代碼：invalid、busy、failed。
type LaunchError struct {
	Code string
	Msg  string
}

func (e *LaunchError) Error() string { return e.Msg }

// ChangeLaunch 切換會話的帳號與工作目錄，下一回合生效。只給擁有者呼叫（api 層檢查）。
func ChangeLaunch(database *db.DB, sessionID string, req LaunchRequest) (LaunchResult, error) {
	release, err := admitWork()
	if err != nil {
		return LaunchResult{}, &LaunchError{Code: "busy", Msg: "伺服器正在更新，請稍後再試"}
	}
	defer release()
	dl := dispatchLock(sessionID)
	dl.Lock()
	defer dl.Unlock()
	return changeLaunchLocked(database, sessionID, req)
}

func changeLaunchLocked(database *db.DB, sessionID string, req LaunchRequest) (LaunchResult, error) {
	fail := func(code, text string) (LaunchResult, error) {
		return LaunchResult{}, &LaunchError{Code: code, Msg: text}
	}
	s, err := database.GetSession(sessionID)
	if err != nil {
		return fail("failed", "找不到這個會話")
	}
	if s.AgentType == agent.TypeTelegram {
		return fail("invalid", "Telegram 會話沒有帳號或工作目錄可以切換")
	}
	_, permWait := permPending(sessionID)
	if modeExitPending(sessionID) || taskIsActive(sessionID) || shellTaskActive(sessionID) || runNowPending(sessionID) != nil ||
		permWait || questionPending(sessionID) != nil || peekShellPending(sessionID) != nil ||
		strings.TrimSpace(s.PendingDenials) != "" || strings.TrimSpace(s.ShellPending) != "" || s.Status != db.SessionStatusIdle {
		return fail("busy", "這一回合結束後才能切換帳號或工作目錄")
	}
	if codexCleanupBlocked(s) {
		return fail("busy", codexCleanupMessage)
	}

	profile := strings.TrimSpace(req.Profile)
	switch profile {
	case "":
		profile = s.AgentProfile
	case agent.ServerAccountName:
		profile = ""
	}
	if profile != s.AgentProfile && !agent.SupportsAccounts(s.AgentType) {
		return fail("invalid", agent.ErrAccountsUnsupported.Error())
	}
	newAcc, err := ResolveAccount(s.AgentType, profile)
	if err != nil {
		return fail("invalid", err.Error())
	}
	workDir := strings.TrimSpace(req.WorkDir)
	if workDir == "" {
		workDir = s.WorkDir
	}
	if workDir != s.WorkDir {
		if !filepath.IsAbs(workDir) {
			return fail("invalid", "工作目錄必須是絕對路徑")
		}
		if st, err := os.Stat(workDir); err != nil || !st.IsDir() {
			return fail("invalid", "找不到這個工作目錄")
		}
	}
	res := LaunchResult{Profile: profile, WorkDir: workDir}
	if profile == s.AgentProfile && workDir == s.WorkDir {
		return res, nil
	}
	res.Changed = true

	providerID := s.AgentSessionID
	if providerID != "" {
		if req.Carry {
			if oldAcc, oldErr := ResolveAccount(s.AgentType, s.AgentProfile); oldErr == nil {
				res.Carried = copyTranscript(s, providerID, oldAcc, newAcc, workDir)
			}
		}
		if !res.Carried {
			providerID, res.Fresh = "", true
		}
	}
	if err := database.ChangeIdleLaunch(context.Background(), s, profile, workDir, providerID, res.Fresh); err != nil {
		if errors.Is(err, db.ErrLaunchBusy) {
			return fail("busy", err.Error())
		}
		return fail("failed", "無法儲存啟動設定，請稍後再試")
	}
	if err := database.CancelQuotaResume(sessionID); err != nil {
		slog.Info(fmt.Sprintf("[ws] launch cancel quota resume: %v", err))
	}

	note := fmt.Sprintf("已切換啟動設定：帳號「%s」，工作目錄 %s。", launchAgentLabel(s.AgentType, profile), workDir)
	switch {
	case s.AgentSessionID == "":
	case res.Carried:
		note += "對話紀錄已帶過去，agent 記得前面的內容。"
	default:
		note += "對話紀錄沒有帶過去，下一則訊息會附上最近的對話摘錄給 agent。"
	}
	if id, at, err := database.AddMessageWithID(sessionID, "system", note, ""); err == nil {
		BroadcastSessionMessage(sessionID, "message", note, "system", "", id, at)
	}
	hub.Broadcast(sessionID, serverMsg{Type: "launch_changed", AgentProfile: profile, WorkDir: workDir})
	if update, err := queueUpdate(database, sessionID); err == nil {
		hub.Broadcast(sessionID, update)
	}
	NotifySessionsChanged()
	return res, nil
}

// copyTranscript 把 CLI 對話紀錄複製到新帳號／新目錄；runner 不支援或失敗時回 false。
func copyTranscript(s *db.Session, providerID string, oldAcc, newAcc *agent.Account, workDir string) bool {
	runner, err := agent.NewRunner(s.AgentType)
	if err != nil {
		return false
	}
	copier, ok := runner.(agent.TranscriptCopier)
	if !ok {
		return false
	}
	err = copier.CopyTranscript(providerID,
		agent.TranscriptPlace{Account: oldAcc, WorkDir: s.WorkDir},
		agent.TranscriptPlace{Account: newAcc, WorkDir: workDir})
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] 切換啟動設定時複製對話紀錄失敗 session=%s: %v", s.ID, err))
		return false
	}
	return true
}

// launchExcerpt 組切換後重開第一輪要附的對話摘錄；沒有可用內容時回空字串。
func launchExcerpt(database *db.DB, sessionID string, beforeID int64) string {
	msgs, err := database.RecentConversation(sessionID, launchExcerptMessages+1)
	if err != nil {
		return ""
	}
	var b strings.Builder
	n := 0
	for _, m := range msgs {
		if beforeID > 0 && m.ID >= beforeID {
			continue
		}
		text := m.Content
		if m.ResultText != "" && m.Role == "claude" {
			text = m.ResultText
		}
		if r := []rune(text); len(r) > launchExcerptRunes {
			text = string(r[:launchExcerptRunes]) + "…"
		}
		who := "使用者"
		if m.Role == "claude" {
			who = "agent"
		}
		fmt.Fprintf(&b, "[%s]\n%s\n\n", who, strings.TrimSpace(text))
		n++
	}
	if n == 0 {
		return ""
	}
	return "這個會話剛切換了帳號或工作目錄，之前的 CLI 對話沒有帶過來。以下是最近的對話摘錄，請先據此接續：\n\n" +
		b.String() + "---\n以下是使用者的新訊息：\n"
}
