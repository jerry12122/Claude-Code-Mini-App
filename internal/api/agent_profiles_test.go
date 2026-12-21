package api

import (
	"io"
	"net/http/httptest"
	"os"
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
	h := NewAgentProfileHandler(database, nil)
	app.Get("/agent-profiles", h.List)
	app.Put("/agent-profiles/:agent/:name", h.Save)
	app.Delete("/agent-profiles/:agent/:name", h.Delete)
	app.Put("/agent-config-dirs/:agent", h.SaveDefaultDir)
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

func TestChangeLaunchAPI(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/launch_api.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	cfgWork := t.TempDir()
	ws.SetAccountSource(func() ([]agent.AccountDef, error) {
		return []agent.AccountDef{{Agent: agent.TypeClaude, Name: "personal"}, {Agent: agent.TypeClaude, Name: "work", Env: map[string]string{"CLAUDE_CONFIG_DIR": cfgWork}}}, nil
	})
	defer ws.SetAccountSource(nil)
	oldDir, newDir := t.TempDir(), t.TempDir()
	s, err := ws.CreateSession(database, db.Session{Name: "x", AgentType: agent.TypeClaude, WorkDir: oldDir})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateAgentSessionID(s.ID, "11111111-2222-4333-8444-555555555555"); err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	h := NewAgentProfileHandler(database, nil)
	app.Post("/sessions/:id/launch", h.ChangeLaunch)
	// 找不到原本的紀錄時改成重開，下一輪附摘錄
	// 既有會話不能換工作目錄：帶 work_dir 一律拒絕，帳號也不會換
	code, body := doProfile(t, app, "POST", "/sessions/"+s.ID+"/launch", `{"agent_profile":"work","work_dir":"`+filepath.ToSlash(newDir)+`","carry":true}`, false)
	if code != 400 || !strings.Contains(body, "不能換工作目錄") {
		t.Fatalf("帶 work_dir 應拒絕：%d %s", code, body)
	}
	if got, _ := database.GetSession(s.ID); got.AgentProfile != "" || got.WorkDir != oldDir {
		t.Fatalf("拒絕後不應改動：%+v", got)
	}
	code, body = doProfile(t, app, "POST", "/sessions/"+s.ID+"/launch", `{"agent_profile":"work","carry":true}`, false)
	if code != 200 || !strings.Contains(body, `"fresh":true`) {
		t.Fatalf("launch %d %s", code, body)
	}
	got, _ := database.GetSession(s.ID)
	if got.AgentProfile != "work" || got.AgentSessionID != "" || !got.LaunchHandoff || got.WorkDir != oldDir {
		t.Fatalf("got %+v", got)
	}
	// #67：切回伺服器預設登入
	if code, body = doProfile(t, app, "POST", "/sessions/"+s.ID+"/launch", `{"agent_profile":"@server"}`, false); code != 200 || !strings.Contains(body, `"changed":true`) {
		t.Fatalf("切回伺服器預設登入 %d %s", code, body)
	}
	if got, _ = database.GetSession(s.ID); got.AgentProfile != "" {
		t.Fatalf("應存成空字串：%+v", got)
	}
	if code, body = doProfile(t, app, "POST", "/sessions/"+s.ID+"/launch", `{"agent_profile":"@server"}`, false); code != 200 || !strings.Contains(body, `"changed":false`) {
		t.Fatalf("已經是伺服器預設登入時不算切換 %d %s", code, body)
	}
	if code, _ = doProfile(t, app, "POST", "/sessions/"+s.ID+"/launch", `{"agent_profile":"gone"}`, false); code != 400 {
		t.Fatalf("不存在的帳號：%d", code)
	}
}

func TestAgentDefaultConfigDirAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	app := newProfileApp(t, nil)

	code, body := doProfile(t, app, "GET", "/agent-profiles", "", false)
	if code != 200 || !strings.Contains(body, `"default_source":"home"`) || !strings.Contains(body, `"default_exists":false`) {
		t.Fatalf("家目錄沒有 .claude 時應顯示找不到：%d %s", code, body)
	}
	if code, body = doProfile(t, app, "PUT", "/agent-config-dirs/claude", `{"dir":"`+filepath.ToSlash(filepath.Join(home, "nope"))+`"}`, false); code != 400 {
		t.Fatalf("不存在的資料夾應拒絕：%d %s", code, body)
	}
	if code, _ = doProfile(t, app, "PUT", "/agent-config-dirs/claude", `{"dir":"relative/dir"}`, false); code != 400 {
		t.Fatalf("相對路徑應拒絕：%d", code)
	}
	if code, _ = doProfile(t, app, "PUT", "/agent-config-dirs/claude", `{"dir":"/tmp"}`, true); code != 403 {
		t.Fatalf("MCP 憑證不能改：%d", code)
	}

	dir := filepath.Join(home, "elsewhere", ".claude")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(`{"claudeAiOauth":{"accessToken":"tok-secret","subscriptionType":"pro"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"me@example.com"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	code, body = doProfile(t, app, "PUT", "/agent-config-dirs/claude", `{"dir":"~/elsewhere/.claude"}`, false)
	if code != 200 || !strings.Contains(body, `"default_source":"settings"`) || !strings.Contains(body, `"default_login":"yes"`) {
		t.Fatalf("指定後應改用指定位置並看到登入：%d %s", code, body)
	}
	// 伺服器預設登入也要列出 email 和方案，但不能帶出 token
	if !strings.Contains(body, `"default_identity":{"email":"me@example.com","plan":"pro","method":"oauth"}`) || strings.Contains(body, "tok-secret") {
		t.Fatalf("伺服器預設登入的帳號資訊：%s", body)
	}
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != dir {
		t.Fatalf("子程序環境應帶指定位置，得到 %q", got)
	}
	if got := agent.DefaultConfigDir(agent.TypeClaude); got != dir {
		t.Fatalf("DefaultConfigDir = %q", got)
	}

	code, body = doProfile(t, app, "PUT", "/agent-config-dirs/claude", `{"dir":""}`, false)
	if code != 200 || !strings.Contains(body, `"default_source":"home"`) {
		t.Fatalf("清掉後應回到自動偵測：%d %s", code, body)
	}
	if _, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Fatal("取消指定後應還原成原本沒有設 CLAUDE_CONFIG_DIR")
	}
}

// 帶 MCP 憑證的請求不只要回 403，也不能真的改到帳號或預設設定目錄。
func TestAgentProfilesAgentCredentialChangesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	app := newProfileApp(t, nil)
	if code, _ := doProfile(t, app, "PUT", "/agent-profiles/claude/sneaky", `{"label":"x"}`, true); code != 403 {
		t.Fatalf("新增帳號應拒絕：%d", code)
	}
	if code, _ := doProfile(t, app, "PUT", "/agent-config-dirs/claude", `{"dir":"`+filepath.ToSlash(home)+`"}`, true); code != 403 {
		t.Fatalf("指定設定目錄應拒絕：%d", code)
	}
	_, body := doProfile(t, app, "GET", "/agent-profiles", "", false)
	if strings.Contains(body, "sneaky") || strings.Contains(body, `"default_source":"settings"`) {
		t.Fatalf("被拒絕的請求不該留下任何變更：%s", body)
	}
	if _, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Fatal("被拒絕的請求不該改到子程序環境")
	}
}
