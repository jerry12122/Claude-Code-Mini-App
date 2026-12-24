package ws

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// recordSessionFailure 把 run 失敗的原始錯誤文字存進 session，供外部 agent 經 MCP list_sessions 查詢。
// 寫入失敗只記 log，不影響原本的失敗處理流程。
func recordSessionFailure(database *db.DB, sessionID, text string) {
	if err := database.SetSessionLastError(sessionID, text); err != nil {
		slog.Info(fmt.Sprintf("[ws] SetSessionLastError: %v", err))
	}
}

// clearSessionFailure 在 run 成功後清掉失敗紀錄。
func clearSessionFailure(database *db.DB, sessionID string) {
	if err := database.ClearSessionLastError(sessionID); err != nil {
		slog.Info(fmt.Sprintf("[ws] ClearSessionLastError: %v", err))
	}
}

// failureNotice 是失敗時寫進對話的那一行。
func failureNotice(errText string) string {
	r := []rune(strings.TrimSpace(errText))
	if len(r) > 800 {
		r = append(r[:800], '…')
	}
	return "⚠️ 執行失敗：" + string(r)
}

// noteFailure 把失敗原因留在對話裡：廣播的 error 一般回合畫面不顯示，重開後也要看得到。
// CLI 自己已經把錯誤當回覆內容送出時（例如模型名稱錯）不重複寫。
func (t *runTurn) noteFailure() {
	errText := strings.TrimSpace(t.errText)
	if errText == "" {
		return
	}
	notice := failureNotice(errText)
	if m, err := t.h.database.MessageByID(t.h.sessionID, t.msgID); err == nil && m.Content != "" {
		if strings.Contains(m.Content, errText) {
			return
		}
		notice = "\n\n" + notice
	}
	t.appendNotice(notice)
}
