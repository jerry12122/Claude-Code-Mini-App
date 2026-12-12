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
}

func (h *wsConn) onSecretCancel(msg clientMsg) {
	if !h.canUseSecrets() {
		h.send(serverMsg{Type: "error", Content: "只有擁有者可以取消密文提示"})
		return
	}
	if err := CancelSecretPrompt(h.sessionID, msg.PromptID); err != nil {
		h.sendSecretError(msg.PromptID, err.Error())
		return
	}
	slog.Info(fmt.Sprintf("[ws] secret_cancel prompt=%s", msg.PromptID))
}

func (h *wsConn) onCommandApprovalDecision(msg clientMsg) {
	if !h.canUseSecrets() {
		h.send(serverMsg{Type: "error", Content: "只有擁有者可以核准指令"})
		return
	}
	if err := DecideCommandApproval(h.sessionID, msg.ApprovalID, msg.Allow); err != nil {
		h.send(serverMsg{Type: "secret_error", Content: err.Error(), Approval: &commandApprovalMsg{ApprovalID: msg.ApprovalID}})
		return
	}
	slog.Info(fmt.Sprintf("[ws] command_approval_decision approval=%s allow=%v", msg.ApprovalID, msg.Allow))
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
