package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// MCP 憑證走 REST 也不能建立或設定更高的權限；使用者的請求不受影響。
func TestAgentCredentialCannotRaiseThroughREST(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/raise.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	s, err := database.CreateSession("s", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	room, err := database.CreateRoom("tasks", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, `{"work_dir":"x"}`); err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Use(func(c *fiber.Ctx) error {
		if c.Get("X-Agent") != "" {
			c.Locals("mcp_agent", true)
		}
		return c.Next()
	})
	sh, rh, th := NewSessionHandler(database), &RoomsHandler{db: database}, &TasksHandler{db: database}
	app.Post("/sessions", sh.Create)
	app.Patch("/sessions/:id", sh.Patch)
	app.Put("/rooms/:id", rh.Update)
	app.Post("/rooms/:id/tasks", th.Create)

	do := func(method, path, body string, asAgent bool) int {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if asAgent {
			req.Header.Set("X-Agent", "1")
		}
		res, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/sessions", `{"name":"a","permission_mode":"bypassPermissions"}`},
		{"POST", "/sessions", `{"name":"a","cli_extra_args":["--dangerously-skip-permissions"]}`},
		{"PATCH", "/sessions/" + s.ID, `{"cli_extra_args":["--dangerously-skip-permissions"]}`},
		{"PUT", "/rooms/" + room.ID, `{"name":"改名","task_defaults":{"work_dir":"x","permission_mode":"bypassPermissions"}}`},
		{"POST", "/rooms/" + room.ID + "/tasks", `{"title":"t","permission_mode":"bypassPermissions"}`},
	} {
		if code := do(c.method, c.path, c.body, true); code != 403 {
			t.Errorf("agent %s %s %s = %d，預期 403", c.method, c.path, c.body, code)
		}
	}
	if got, _ := database.GetRoom(room.ID); got.Name != "tasks" {
		t.Errorf("被擋的更新不能改到一半: %q", got.Name)
	}
	for _, body := range []string{`{"name":"a"}`, `{"name":"a","permission_mode":"auto"}`} {
		if code := do("POST", "/sessions", body, true); code >= 300 {
			t.Errorf("agent 建立 %s 應可行: %d", body, code)
		}
	}
	if code := do("POST", "/sessions", `{"name":"a","permission_mode":"bypassPermissions","cli_extra_args":["--verbose"]}`, false); code >= 300 {
		t.Errorf("使用者建立不受影響: %d", code)
	}
}
