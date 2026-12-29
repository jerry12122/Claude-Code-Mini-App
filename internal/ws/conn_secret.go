// wsConn 處理臨時密文傳輸的 secret_submit／secret_cancel。密文只在這裡被解析進記憶體：
// 這些訊息不走聊天輸入路徑、不寫資料庫，日誌只記類型與 prompt id。

package ws

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// canUseSecrets：只有擁有者的一般連線能收到密文提示、提交或取消。
// 分享訪客、唯讀、MCP agent 與工作室喚醒連線一律排除。
func (h *wsConn) canUseSecrets() bool {
	return !h.isGuest && !h.mcpAgent && !h.roomWake
}

// onSecretMsg 分派三種只給擁有者的密文訊息。
func (h *wsConn) onSecretMsg(msg clientMsg) {
	switch msg.Type {
	case "secret_submit":
		h.onSecretSubmit(msg)
	case "secret_cancel":
		h.onSecretCancel(msg)
	case "command_approval_decision":
		h.onCommandApprovalDecision(msg)
	}
}

// rejectMalformedSecretSubmit：secret_submit 的 JSON 整則解析失敗（例如 ttl 是 1.5）時回錯誤，不靜默吞掉。
func (h *wsConn) rejectMalformedSecretSubmit(raw []byte) {
	var envelope struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Type == "secret_submit" {
		h.send(serverMsg{Type: "secret_error", Content: errBadSubmission.Error(), SecretPrompt: &secretPromptMsg{}})
	}
}

func (h *wsConn) onSecretSubmit(msg clientMsg) {
	if !h.canUseSecrets() {
		h.send(serverMsg{Type: "error", Content: "只有擁有者可以提供密文"})
		return
	}
	secretID := promptSecretID(h.sessionID, msg.PromptID)
	err := SubmitSecret(h.sessionID, msg.PromptID, secretSubmission{
		ClientPublicKey: msg.ClientPublicKey, Nonce: msg.Nonce, Ciphertext: msg.Ciphertext,
		TTLSeconds: msg.TTLSeconds, SingleUse: msg.SingleUse,
	})
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] secret_submit 被拒絕 prompt=%s: %v", msg.PromptID, err))
		h.sendSecretError(msg.PromptID, err.Error())
		return
	}
	slog.Info(fmt.Sprintf("[ws] secret_submit 已接受 prompt=%s", msg.PromptID))
	h.wakeAgent(fmt.Sprintf("[系統通知] 使用者已在輸入卡提供密文 %q。請接續剛才的工作，用 run_with_secret 使用它。", secretID), secretStoredUnused(secretID))
}

// wakeAgent 在使用者操作完密文卡後替他「說一聲」，省得他再打字叫 agent 繼續。
// agent 這一輪還沒收尾（還在寫回覆，或程序在 result 後仍活著、畫面已顯示閒置）時不插訊息，
// 改等這一輪成功收尾再送；送之前用 still 確認 agent 沒有在同一輪自己處理掉，避免多跑一輪。
func (h *wsConn) wakeAgent(text string, still func() bool) {
	if deferWakeIfBusy(h.sessionID, deferredWake{text: text, still: still}) {
		return
	}
	secretWake(h, text)
}

// SetSecretWake 讓跨套件的測試攔截喚醒訊息（避免真的啟動 agent 行程）；回傳還原函式。
func SetSecretWake(f func(sessionID, text string)) (restore func()) {
	old := secretWake
	secretWake = func(h *wsConn, text string) { f(h.sessionID, text) }
	return func() { secretWake = old }
}

// secretWake 把喚醒訊息當作使用者輸入送出；var：測試替換。
var secretWake = func(h *wsConn, text string) {
	h.dispatcher.Dispatch(clientMsg{Type: "input", Data: text})
}

func (h *wsConn) onSecretCancel(msg clientMsg) {
	if !h.canUseSecrets() {
		h.send(serverMsg{Type: "error", Content: "只有擁有者可以取消密文提示"})
		return
	}
	secretID := promptSecretID(h.sessionID, msg.PromptID)
	if err := CancelSecretPrompt(h.sessionID, msg.PromptID); err != nil {
		h.sendSecretError(msg.PromptID, err.Error())
		return
	}
	slog.Info(fmt.Sprintf("[ws] secret_cancel prompt=%s", msg.PromptID))
	h.wakeAgent(fmt.Sprintf("[系統通知] 使用者取消了密文 %q 的輸入卡。不要重複索取，先問使用者下一步。", secretID), secretCancelUnreported(secretID))
}

func (h *wsConn) onCommandApprovalDecision(msg clientMsg) {
	if !h.canUseSecrets() {
		h.send(serverMsg{Type: "error", Content: "只有擁有者可以核准指令"})
		return
	}
	if err := DecideCommandApproval(h.sessionID, msg.ApprovalID, msg.Allow, msg.Remember); err != nil {
		h.send(serverMsg{Type: "secret_error", Content: err.Error(), Approval: &commandApprovalMsg{ApprovalID: msg.ApprovalID}})
		return
	}
	slog.Info(fmt.Sprintf("[ws] command_approval_decision approval=%s allow=%v remember=%v", msg.ApprovalID, msg.Allow, msg.Remember))
	if msg.Allow {
		h.wakeAgent(fmt.Sprintf("[系統通知] 使用者已核准指令（approval_id=%s）。請用完全相同的參數與這個 approval_id 再呼叫 run_with_secret。", msg.ApprovalID),
			approvalAwaitingAgent(h.sessionID, msg.ApprovalID, "approved"))
		return
	}
	h.wakeAgent(fmt.Sprintf("[系統通知] 使用者拒絕了指令（approval_id=%s）。不要重試同一個指令，先問使用者下一步。", msg.ApprovalID),
		approvalAwaitingAgent(h.sessionID, msg.ApprovalID, "denied"))
}

func (h *wsConn) sendSecretError(promptID, reason string) {
	h.send(serverMsg{Type: "secret_error", Content: reason, SecretPrompt: &secretPromptMsg{PromptID: promptID}})
}

// restoreSecretPrompts 把重連前仍待處理的提示補送給這條連線。
func (h *wsConn) restoreSecretPrompts() {
	if !h.canUseSecrets() {
		return
	}
	for _, p := range PendingSecretPrompts(h.sessionID) {
		p := p
		h.send(serverMsg{Type: "secret_prompt", SecretPrompt: &p})
	}
	for _, a := range PendingCommandApprovals(h.sessionID) {
		a := a
		h.send(serverMsg{Type: "command_approval", Approval: &a})
	}
}
