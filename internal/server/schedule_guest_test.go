package server

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// 排程能讓伺服器定時對會話下指令：寫入要擋掉 mcp_token，否則 agent 能替自己安排下一次執行。
// 訪客分支由 authMiddleware 擋下，所以四條路由都必須掛它。
func TestScheduleRoutesAreOwnerOnly(t *testing.T) {
	src, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{
		`app.Get("/schedules", authMiddleware, settingsOwnerOnly,`,
		`app.Post("/schedules", authMiddleware, settingsOwnerOnly,`,
		`app.Patch("/schedules/:id", authMiddleware, settingsOwnerOnly,`,
		`app.Delete("/schedules/:id", authMiddleware, settingsOwnerOnly,`,
	} {
		if !strings.Contains(string(src), route) {
			t.Errorf("缺少 %s", route)
		}
	}
	app := fiber.New()
	app.Post("/x", func(c *fiber.Ctx) error { c.Locals("mcp_agent", true); return c.Next() }, settingsOwnerOnly,
		func(c *fiber.Ctx) error { return c.SendStatus(204) })
	res, err := app.Test(httptest.NewRequest("POST", "/x", nil))
	if err != nil || res.StatusCode != 403 {
		t.Fatalf("agent 應被拒絕：%v %v", res, err)
	}
}
