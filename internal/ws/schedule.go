package ws

import (
	"log/slog"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// onScheduleRun 只在伺服器的喚醒連線上有效。回 schedule_ran：started=true 代表已送出；
// 否則 content 是原因，code=failed 代表該算一次失敗，沒有 code 代表單純跳過。
func (h *wsConn) onScheduleRun(msg clientMsg) {
	if !h.roomWake {
		return
	}
	reason, err := h.dispatcher.runScheduled(msg.Data, msg.FreshContext)
	started := err == nil && reason == ""
	ack := serverMsg{Type: "schedule_ran", Started: &started, Content: reason}
	if err != nil {
		ack.Code, ack.Content = "failed", err.Error()
	}
	h.send(ack)
}

// ScheduleUnsupported 回傳這個會話不能排程的原因；可以就回空字串。建立排程與執行時共用。
func ScheduleUnsupported(s *db.Session) string {
	if s.AgentType == agent.TypeTelegram || s.InputMode == "shell" || isCodexQuestionsMode(s) {
		return "這個會話的模式不支援排程"
	}
	return ""
}

// runScheduled 在 dispatch 鎖內決定跑或跳過：檢查與送出之間不會有別的訊息插進來。
// 跳過時什麼都不寫，佇列不新增也不暫停。
func (d *sessionDispatcher) runScheduled(prompt string, fresh bool) (skip string, err error) {
	release, admitErr := admitWork()
	if admitErr != nil {
		return "桌面版正在更新", nil
	}
	defer release()
	dl := dispatchLock(d.sessionID)
	dl.Lock()
	defer dl.Unlock()
	s, err := d.database.GetSession(d.sessionID)
	if err != nil {
		return "", err
	}
	if skip, err = d.scheduleSkipReason(s); skip != "" || err != nil {
		return skip, err
	}
	if fresh {
		// 只清續接，不走一般重置：對話紀錄與佇列要留著。
		if err := d.database.UpdateAgentSessionID(d.sessionID, ""); err != nil {
			return "", err
		}
		clearLiveAgentSession(d.sessionID)
		if err := d.database.ResetGlobalInstructionSent(d.sessionID); err != nil {
			return "", err
		}
	}
	return "", d.start(clientMsg{Data: prompt}, nil)
}

func (d *sessionDispatcher) scheduleSkipReason(s *db.Session) (string, error) {
	if reason := ScheduleUnsupported(s); reason != "" {
		return reason, nil
	}
	if s.Status != db.SessionStatusIdle || d.busy(s) || strings.TrimSpace(s.ShellPending) != "" || taskSessionQueued(d.database, d.sessionID) {
		return "會話忙碌", nil
	}
	state, _, _, err := d.database.GetQuotaResume(d.sessionID)
	if err != nil {
		return "", err
	}
	if state != db.QuotaResumeNone {
		return "會話在等額度恢復", nil
	}
	queued, err := d.database.CountQueuedMessages(d.sessionID)
	if err != nil {
		return "", err
	}
	if queued > 0 {
		return "佇列還有訊息", nil
	}
	if d.quotaGuard != nil {
		return d.quotaGuard(), nil
	}
	return "", nil
}

// failScheduleRuns 把這個會話進行中的排程記為失敗。
func failScheduleRuns(database *db.DB, sessionID, errText string) {
	pending, err := database.PendingSchedules()
	if err != nil {
		slog.Error("[schedule] pending", "err", err)
		return
	}
	for _, s := range pending {
		if s.SessionID != sessionID {
			continue
		}
		if err := database.FinishScheduleRun(s.ID, errText); err != nil {
			slog.Error("[schedule] finish", "schedule", s.ID, "err", err)
		}
	}
}
