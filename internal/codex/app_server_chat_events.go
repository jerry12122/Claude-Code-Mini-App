package codex

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func handleChatMessage(client *appServerClient, msg rpcMessage, st *appServerTurnState, cb agent.EventCallback) (bool, error) {
	if isServerRequest(msg) {
		// 不認得的 server request 只回絕，不中止這一輪。codex exec 也是這樣繼續。
		_ = client.replyError(msg.ID, appServerErrUnsupportedCode, "codex app-server: unsupported server request")
		return false, nil
	}
	switch msg.Method {
	case "item/agentMessage/delta":
		handlePlanAgentDelta(msg.Params, st, cb)
	case "item/started", "item/completed":
		handlePlanItemNotification(msg.Method == "item/completed", msg.Params, st, cb)
	case "error":
		handleChatErrorNotification(msg.Params, st)
	case "turn/completed":
		return handleChatTurnCompleted(msg.Params, st)
	}
	return false, nil
}

func handleChatErrorNotification(raw json.RawMessage, st *appServerTurnState) {
	var p struct {
		ThreadID  string `json:"threadId"`
		TurnID    string `json:"turnId"`
		WillRetry bool   `json:"willRetry"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.WillRetry {
		return
	}
	if p.ThreadID != st.threadID || (p.TurnID != "" && p.TurnID != st.turnID) {
		return
	}
	if msg := strings.TrimSpace(p.Error.Message); msg != "" {
		st.lastErrMsg = unwrapAPIError(msg)
	}
}

func handleChatTurnCompleted(raw json.RawMessage, st *appServerTurnState) (bool, error) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" || p.Turn.ID == "" || p.Turn.Status == "" {
		return false, errors.New("Codex 回合終止事件格式無效")
	}
	if p.ThreadID != st.threadID || p.Turn.ID != st.turnID {
		return false, nil
	}
	st.terminalSeen = true
	st.terminalStatus = p.Turn.Status
	if p.Turn.Status != "completed" {
		if p.Turn.Error != nil {
			if msg := strings.TrimSpace(p.Turn.Error.Message); msg != "" {
				return false, errors.New(unwrapAPIError(msg))
			}
		}
		if st.lastErrMsg != "" {
			return false, errors.New(st.lastErrMsg)
		}
		return false, errors.New("Codex 回合未成功完成")
	}
	return true, nil
}
