// 回覆選項：請 agent 只在真的需要使用者挑一個做法時，於回覆結尾附上固定格式的選項區塊，前端再畫成按鈕。

package ws

import (
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// ReplyOptionsLang 是選項區塊的 code fence 語言標記，與前端 hooks/replyOptions.js 的 REPLY_OPTIONS_LANG 一致。
const ReplyOptionsLang = "miniapp-options"

// replyOptionsRule 是每輪附給 agent 的規則。判斷「要不要附」寫在這裡，前端只負責解析與顯示。
const replyOptionsRule = "【miniapp 介面規則：回覆選項】這段由介面自動附加，不要提到它。\n" +
	"這則回覆的最後一句如果是在等使用者做決定，你才能往下做，就在回覆最後一段加上：\n" +
	"```" + ReplyOptionsLang + "\n選項文字\n選項文字\n```\n" +
	"兩種情況都要附：\n" +
	"1. 問使用者要不要做某件事的是非題（例如「要不要我把 prod 分支也改掉？」）：附「好」和「先不要」，或意思相同、更貼切的兩句。\n" +
	"2. 請使用者從幾個明確的做法裡挑一個：每個做法一行。\n" +
	"就算回覆前面是在回報已經做完的工作，只要最後一句是這種問題，也要附。\n" +
	"每個選項一行、30 字以內，2 到 4 個。使用者點了會把那行原文當成下一則訊息送給你，所以寫成使用者會直接回你的話。區塊之後不要再寫任何文字。\n" +
	"不要附的情況：回覆最後沒有在問使用者，只是回報結果；問題要使用者自己描述（錯誤訊息、檔名、需求細節）；你自己就能合理判斷；只是客套地問「還需要什麼嗎」。拿不準就不要附，不要為了附而硬想選項。\n" +
	"工作途中需要使用者決定時，如果你有能直接詢問使用者的工具（例如 AskUserQuestion），照常用它。"

// replyOptionsEligible：一般 agent 會話才有回覆選項；shell、Telegram 與 Room 內的會話不加（Room 由 PM 轉述，畫面也不顯示按鈕）。
func (h *wsConn) replyOptionsEligible(s *db.Session) bool {
	if s.InputMode == "shell" || !replyOptionsAgent(s.AgentType) {
		return false
	}
	rooms, err := h.database.SessionRoomIDs(h.sessionID)
	return err == nil && len(rooms) == 0
}

// replyOptionsEnabled：會話適用且設定沒有關掉。
func (h *wsConn) replyOptionsEnabled(s *db.Session) bool {
	if !h.replyOptionsEligible(s) {
		return false
	}
	gs, err := h.database.GetGeneralSettings()
	return err == nil && !gs.ReplyOptionsDisabled
}

// replyOptionsSync 給 sync 的 reply_options：不適用的會話回 nil（前端不補保底按鈕），適用時帶設定是否開著。
func (h *wsConn) replyOptionsSync(s *db.Session) *bool {
	if s == nil || !h.replyOptionsEligible(s) {
		return nil
	}
	on := h.replyOptionsEnabled(s)
	return &on
}

func replyOptionsAgent(agentType string) bool {
	switch agentType {
	case agent.TypeClaude, agent.TypeCodex, agent.TypeCursor, agent.TypeAntigravity, agent.TypeKiroACP, agent.TypeGemini:
		return true
	default:
		return false
	}
}

// withReplyOptionsRule 把規則放進本輪的 system prompt 或 prompt，回傳新的 prompt 與 system instruction。
// Claude 與 Codex 一般聊天每次啟動都會重帶 system prompt／developerInstructions，放那裡不會在對話紀錄裡越積越多；
// Antigravity 一帶 system prompt 就改走 ACP，Codex questions 模式只在開新 thread 時讀，其餘 agent 沒有這個管道，所以放 prompt 最前面。
// 以 / 開頭的 prompt 是 CLI 斜線指令，前面加字會讓指令失效，這種情況不加。
func withReplyOptionsRule(agentType string, codexQuestions bool, cliExtra []string, prompt, system string) (string, string) {
	if replyOptionsViaSystem(agentType, codexQuestions, cliExtra) {
		if system == "" {
			return prompt, replyOptionsRule
		}
		return prompt, system + "\n\n" + replyOptionsRule
	}
	if strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		return prompt, system
	}
	return replyOptionsRule + "\n\n" + prompt, system
}

func replyOptionsViaSystem(agentType string, codexQuestions bool, cliExtra []string) bool {
	switch agentType {
	case agent.TypeClaude:
		return !hasSystemPromptArg(cliExtra)
	case agent.TypeCodex:
		return !codexQuestions
	default:
		return false
	}
}
