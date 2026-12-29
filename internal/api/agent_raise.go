package api

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// forbidAgentRaise 擋下帶 MCP 憑證的請求建立或設定略過授權的會話，規則與 MCP 工具一致。
// 自訂 CLI 參數可以夾帶跳過授權的旗標，所以對 agent 一律不收。
func forbidAgentRaise(c *fiber.Ctx, agentType, mode string, cliArgs []string) error {
	if agentCred, _ := c.Locals("mcp_agent").(bool); !agentCred {
		return nil
	}
	if len(cliArgs) > 0 || ws.AgentRaisesPermission(agentType, ws.AgentCreateCeiling, mode) {
		return fiber.NewError(fiber.StatusForbidden, ws.ErrAgentRaise.Error())
	}
	return nil
}

func forbidAgentTaskDefaults(c *fiber.Ctx, raw json.RawMessage) error {
	defaults, err := parseRoomTaskDefaults(raw)
	if err != nil {
		return nil // 格式錯誤由呼叫端回 400
	}
	var d struct {
		AgentType      string `json:"agent_type"`
		PermissionMode string `json:"permission_mode"`
	}
	_ = json.Unmarshal([]byte(defaults), &d)
	return forbidAgentRaise(c, d.AgentType, d.PermissionMode, nil)
}
