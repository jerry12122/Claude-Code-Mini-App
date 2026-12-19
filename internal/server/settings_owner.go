package server

import "github.com/gofiber/fiber/v2"

// settingsOwnerOnly 擋下帶 mcp_token 的請求改設定。
// mcp_token 在 authMiddleware 裡排在內網 IP 檢查之前，持有者可從任何網路呼叫；
// 若也能改設定，就能自己打開「自動允許 ask 規則」或「額度重置後自動繼續」，等於替自己放寬權限。
// 讀取設定不擋，agent 仍可得知目前設定。訪客本來就不在設定路由的允許範圍內。
func settingsOwnerOnly(c *fiber.Ctx) error {
	if agent, _ := c.Locals("mcp_agent").(bool); agent {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "agent 不能修改設定", "code": "forbidden"})
	}
	return c.Next()
}
