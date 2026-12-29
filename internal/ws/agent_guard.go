// MCP 憑證由所有 agent 共用，伺服器分不出是哪個會話在呼叫，所以不能只擋「核准自己」：
// 凡是放行動作或提高權限，一律只接受使用者在畫面上的操作。

package ws

import (
	"errors"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

var (
	ErrAgentApproval = errors.New("AI 不能代替使用者核准；請告訴使用者到該會話的畫面上按允許或拒絕")
	ErrAgentRaise    = errors.New("AI 不能把會話開成略過授權，也不能提高既有會話的權限；請使用者到該會話的輸入列選權限模式，一選就生效。新會話最高可以用 auto（有自動審查）。工作室 PM 可在 create_worker 帶 permission_mode，最高到 PM 自己的權限")
)

// AgentCreateCeiling 是 AI 自己建立會話時能選的最高權限：auto 仍有人（Claude 的審查）在看，略過授權沒有。
const AgentCreateCeiling = "auto"

// AgentRaisesPermission 判斷 AI 要求的模式是否比目前寬鬆；不認得的模式當成提高，不放行。
func AgentRaisesPermission(agentType, current, requested string) bool {
	if requested != "" && agent.NormalizePermissionMode(agentType, requested) != requested {
		return true
	}
	rank := func(mode string) int {
		if mode == "plan" { // 只規劃不動手，不比 default 寬鬆
			return 0
		}
		return permissionRank(mode)
	}
	return rank(requested) > rank(current)
}

// rejectAgent 擋下 MCP 連線的放行與提權訊息；MCP 工具另有同步檢查，這裡防的是拿憑證直接連 WebSocket。
func (h *wsConn) rejectAgent(msg clientMsg) bool {
	if !h.mcpAgent {
		return false
	}
	var reason error
	switch msg.Type {
	case "allow_once", "shell_run", "shell_approve", "shell_allow_once", "shell_allow_remember_workdir":
		reason = ErrAgentApproval
	case "set_mode":
		if s, err := h.database.GetSession(h.sessionID); err != nil || AgentRaisesPermission(s.AgentType, s.PermissionMode, msg.Mode) {
			reason = ErrAgentRaise
		}
	}
	if reason == nil {
		return false
	}
	h.send(serverMsg{Type: "error", Content: reason.Error()})
	return true
}

// WorkerPermissionMode 決定 PM 要求略過授權時執行者的權限：PM 自己有才給得出去。
func WorkerPermissionMode(database *db.DB, roomID, agentType, requested string) string {
	return capManagerTaskPermission(database, roomID, agentType, requested)
}
