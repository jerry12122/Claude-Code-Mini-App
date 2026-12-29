// wsConn 依前端訊息型別分派到各 onXxx。

package ws

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// handleMsg 依訊息型別分派。各 onXxx 做完即返回，等同處理完這則訊息、回到讀取迴圈。
func (h *wsConn) handleMsg(msg clientMsg) {
	unlock, ok := h.codexInputGuard(msg.Type)
	if !ok {
		return
	}
	defer unlock()

	// Shell 直接在主機上執行，不經過 agent 的權限模式：只給擁有者，訪客畫面也沒有開關。
	if h.isGuest && (strings.HasPrefix(msg.Type, "shell_") || msg.Type == "set_input_mode") {
		h.send(serverMsg{Type: "error", Content: "訪客無法使用 Shell"})
		return
	}
	if h.rejectAgent(msg) {
		return
	}

	switch msg.Type {
	case "room_drain":
		h.onRoomDrain()
	case "schedule_run":
		h.onScheduleRun(msg)
	case "quota_resume":
		h.onQuotaResume(msg)
	case "quota_resume_cancel":
		h.onQuotaResumeCancel(msg)
	case "input":
		h.onInput(msg)
	case "steer":
		// 插話可能等到 Ack；不可擋住同一條連線後面的停止。同一條連線依序處理，避免兩則對調。
		h.enqueueSteer(msg)
	case "side_question":
		h.startSide(msg)
	case "side_question_cancel":
		h.cancelSide(msg.RequestID)
	case "queue_remove":
		h.onQueueRemove(msg)
	case "queue_resume":
		h.resumeQueue()
	case "queue_edit":
		h.onQueueEdit(msg)
	case "queue_batch", "queue_batch_cancel":
		h.onQueueBatch(msg)
	case "secret_submit", "secret_cancel", "command_approval_decision":
		h.onSecretMsg(msg)
	case "queue_run_now":
		h.dispatcher.RunNow(msg.ID)
	case "queue_sync":
		h.onQueueSync()
	case "set_input_mode":
		h.onSetInputMode(msg)
	case "set_codex_mode":
		h.onSetCodexMode(msg)
	case "shell_run":
		h.onShellRun(msg)
	case "shell_approve":
		h.onShellApprove(msg)
	case "shell_cancel":
		h.onShellCancel()
	case "question_answer":
		h.onQuestionAnswer(msg)
	case "force_retry":
		h.onForceRetry()
	case "allow_once":
		h.onAllowOnce(msg)
	case "deny_once":
		h.onDenyOnce(msg)
	case "set_mode":
		h.onSetMode(msg)
	case "set_model":
		h.onSetModel(msg)
	case "set_effort":
		h.onSetEffort(msg)
	case "compact":
		h.onCompact()
	case "reset_context":
		h.onResetContext(msg)
	case "interrupt":
		h.onInterrupt(msg)
	case "shell_allow_once":
		h.handleShellAllowExecute(false)
	case "shell_allow_remember_workdir":
		h.handleShellAllowExecute(true)
	case "shell_deny":
		h.onShellDeny()
	case "shell_exec":
		h.onShellExec(msg)
	case "refresh_quota":
		h.onRefreshQuota(msg)
	}
}

// codexInputGuard：Codex 會話切換輸入模式或跑 shell 前，先拿 dispatchLock，
// 並確認沒有收尾中的 Codex 程序或進行中的 Plan 問答回合。
// ok 為 true 時，呼叫端必須在整則訊息處理完才呼叫 unlock（鎖要罩住後面的處理）；
// ok 為 false 表示已回錯誤且鎖已放開，不要再處理這則訊息。
func (h *wsConn) codexInputGuard(msgType string) (unlock func(), ok bool) {
	if h.agentType != agent.TypeCodex {
		return func() {}, true
	}
	switch msgType {
	case "set_input_mode", "shell_run", "shell_approve", "shell_exec", "shell_allow_once", "shell_allow_remember_workdir":
	default:
		return func() {}, true
	}
	dl := dispatchLock(h.sessionID)
	dl.Lock()
	if modeExitPending(h.sessionID) || runNowPending(h.sessionID) != nil {
		h.send(serverMsg{Type: "error", Code: "busy", Content: "Codex 程序仍在收尾，請稍後再試"})
		dl.Unlock()
		return nil, false
	}
	if s, err := h.database.GetSession(h.sessionID); err == nil && isCodexQuestionsMode(s) && taskIsActive(h.sessionID) {
		h.send(serverMsg{Type: "error", Code: "busy", Content: "請先結束目前的 Codex Plan 問答回合"})
		dl.Unlock()
		return nil, false
	}
	return dl.Unlock, true
}

// onRoomDrain 只在工作室喚醒連線上有效：把佇列送完並回 room_drained。
func (h *wsConn) onRoomDrain() {
	if !h.roomWake {
		return
	}
	ack := serverMsg{Type: "room_drained"}
	if err := h.dispatcher.drain(true); errors.Is(err, errCodexQuestionsUnsupported) {
		ack.Code = "unsupported"
		h.send(serverMsg{Type: "error", Code: ack.Code, Content: err.Error()})
	}
	h.send(ack)
}

func (h *wsConn) onQueueRemove(msg clientMsg) {
	if err := RemoveQueuedMessage(h.database, h.sessionID, msg.ID); err != nil {
		slog.Info(fmt.Sprintf("[ws] DeleteQueuedMessage: %v", err))
		h.send(serverMsg{Type: "error", Content: err.Error()})
	}
}

func (h *wsConn) onShellCancel() {
	if takeShellPending(h.sessionID) != nil {
		h.broadcast(serverMsg{Type: "shell_approval_cancelled"})
		h.broadcast(serverMsg{Type: "status", Value: idleUIStatus(h.database, h.sessionID)})
	}
}

// onQuestionAnswer 只接受擁有者連線的回答，且答案必須是有效 UTF-8。
func (h *wsConn) onQuestionAnswer(msg clientMsg) {
	if !h.canUseCodexQuestions() {
		h.send(serverMsg{Type: "question_error", RequestID: msg.RequestID, Content: "只有使用者擁有者連線可以回答確認，MCP 不可代答"})
		return
	}
	if msg.invalidUTF8 {
		h.send(serverMsg{Type: "question_error", RequestID: msg.RequestID, Content: "回答必須是有效 UTF-8"})
		return
	}
	if err := questionResolve(h.sessionID, msg.RequestID, msg.Answers); err != nil {
		h.send(serverMsg{Type: "question_error", RequestID: msg.RequestID, Content: err.Error()})
	}
}

func (h *wsConn) onShellDeny() {
	sess, err := h.database.GetSession(h.sessionID)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] GetSession (shell_deny): %v", err))
		return
	}
	pendingJSON := sess.ShellPending
	if strings.TrimSpace(pendingJSON) == "" {
		return
	}
	// 允許已取走待確認後再收到拒絕，不可把正在跑的指令狀態蓋成閒置。
	if !h.takeShellPendingJSON(pendingJSON) {
		return
	}
	clearInMemoryShellApproval(h.sessionID)
	h.finishTakenShellPendingIdle()
}
