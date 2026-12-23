package ws

import (
	"fmt"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// 既有會話不能切換帳號。這裡留下的是舊切換留下、下一輪還可能用到的摘錄，
// 以及額度提醒卡顯示帳號名稱用的標籤。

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

// launchExcerpt 組切換後重開第一輪要附的對話摘錄；沒有可用內容時回空字串。
// 只服務升級前已經切過帳號、且 launch_handoff 仍為真的會話。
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

// acpResumeExcerpt 在 ACP 載入舊會話失敗、改開新對話時附上最近摘錄。
func acpResumeExcerpt(database *db.DB, sessionID string, beforeID int64) string {
	excerpt := launchExcerpt(database, sessionID, beforeID)
	if excerpt == "" {
		return ""
	}
	return strings.Replace(excerpt, "這個會話剛切換了帳號或工作目錄，之前的 CLI 對話沒有帶過來。", "先前的 agy 對話無法用 ACP 載入。", 1)
}
