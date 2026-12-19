package api

import (
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func newProfileApp(t *testing.T, fromConfig []agent.AccountDef) *fiber.App {
	t.Helper()
	database, err := db.Open(t.TempDir() + "/profiles_api.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	ws.SetAccountSource(func() ([]agent.AccountDef, error) {
		recs, err := database.ListAgentProfiles()
		if err != nil {
			return nil, err
		}
		var web []agent.AccountDef
		for _, r := range recs {
			web = append(web, agent.AccountDef{Agent: r.AgentType, Name: r.Name, Label: r.Label, Env: r.Env, Unset: r.Unset, Default: r.IsDefault})
		}
		return agent.MergeAccountDefs(fromConfig, web), nil
	})
	t.Cleanup(func() { ws.SetAccountSource(nil) })
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Use(func(c *fiber.Ctx) error {
		if c.Get("X-Agent") != "" {
			c.Locals("mcp_agent", true)
		}
		return c.Next()
	})
	h := NewAgentProfileHandler(database)
	app.Get("/agent-profiles", h.List)
	app.Put("/agent-profiles/:agent/:name", h.Save)
	app.Delete("/agent-profiles/:agent/:name", h.Delete)
	return app
}

func doProfile(t *testing.T, app *fiber.App, method, path, body string, agentCred bool) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if agentCred {
		req.Header.Set("X-Agent", "1")
	}
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

func TestAgentProfilesAPI(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "claude-work")
	app := newProfileApp(t, []agent.AccountDef{{Agent: agent.TypeCodex, Name: "work", Env: map[string]string{"CODEX_HOME": t.TempDir()}}})

	code, body := doProfile(t, app, "PUT", "/agent-profiles/claude/work", `{"label":"公司","config_dir":"`+filepath.ToSlash(dir)+`","env":{"ANTHROPIC_API_KEY":"sk-secret-123"},"unset":["ANTHROPIC_BASE_URL"],"default":true}`, false)
	if code != 200 {
		t.Fatalf("save %d %s", code, body)
	}
	if strings.Contains(body, "sk-secret-123") {
		t.Fatal("API key 不能回傳給前端")
	}
	if !strings.Contains(body, `"ANTHROPIC_API_KEY"`) || !strings.Contains(body, `"login":"yes"`) {
		t.Fatalf("應列出變數名稱與登入狀態：%s", body)
	}
	// 保留舊值：keep_env 帶名稱就沿用
	if code, body = doProfile(t, app, "PUT", "/agent-profiles/claude/work", `{"label":"公司","config_dir":"`+filepath.ToSlash(dir)+`","keep_env":["ANTHROPIC_API_KEY"]}`, false); code != 200 || !strings.Contains(body, `"ANTHROPIC_API_KEY"`) {
		t.Fatalf("keep_env %d %s", code, body)
	}
	if code, _ = doProfile(t, app, "PUT", "/agent-profiles/claude/work", `{"env":{"NODE_OPTIONS":"--require x"}}`, false); code != 400 {
		t.Fatalf("白名單外的變數應該拒絕：%d", code)
	}
	if code, _ = doProfile(t, app, "PUT", "/agent-profiles/codex/work", `{}`, false); code != 409 {
		t.Fatalf("config.yaml 的帳號網頁上不能改：%d", code)
	}
	if code, _ = doProfile(t, app, "PUT", "/agent-profiles/antigravity/work", `{}`, false); code != 400 {
		t.Fatalf("agy 不支援：%d", code)
	}
	if code, _ = doProfile(t, app, "GET", "/agent-profiles", "", true); code != 403 {
		t.Fatalf("MCP 憑證不能讀：%d", code)
	}
	if code, body = doProfile(t, app, "DELETE", "/agent-profiles/claude/work", "", false); code != 200 || strings.Contains(body, `"name":"work","label":"公司"`) {
		t.Fatalf("delete %d %s", code, body)
	}
}
