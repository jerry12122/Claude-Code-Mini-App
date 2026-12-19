package api

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// AgentProfileHandler 是設定頁「Agent 帳號」的 API。
// 環境變數的值一律不回傳（可能是 API key），只回傳名稱；設定目錄的路徑可以顯示。
type AgentProfileHandler struct {
	db *db.DB
}

func NewAgentProfileHandler(database *db.DB) *AgentProfileHandler {
	return &AgentProfileHandler{db: database}
}

type agentProfileJSON struct {
	AgentType     string   `json:"agent_type"`
	Name          string   `json:"name"`
	Label         string   `json:"label"`
	Default       bool     `json:"default"`
	Source        string   `json:"source"`
	ConfigDir     string   `json:"config_dir"`
	EnvKeys       []string `json:"env_keys"`
	Unset         []string `json:"unset"`
	DirExists     bool     `json:"dir_exists"`
	Login         string   `json:"login"` // yes／no／unknown
	SessionsUsing int      `json:"sessions_using"`
	Error         string   `json:"error,omitempty"`
}

type agentProfilesResponse struct {
	Profiles []agentProfileJSON `json:"profiles"`
	// Agents 是支援多帳號的 agent 與網頁上可以設的變數。
	Agents []agentProfileAgentJSON `json:"agents"`
}

type agentProfileAgentJSON struct {
	AgentType    string   `json:"agent_type"`
	ConfigDirKey string   `json:"config_dir_key"`
	AllowedEnv   []string `json:"allowed_env"`
	DefaultDir   string   `json:"default_dir"`
}

func forbidAgentCredential(c *fiber.Ctx) error {
	if agentCred, _ := c.Locals("mcp_agent").(bool); agentCred {
		return c.Status(403).JSON(fiber.Map{"error": "只有擁有者可以管理 Agent 帳號"})
	}
	return nil
}

// defaultConfigDir 回傳 agent 沒設設定目錄時用的位置。
func defaultConfigDir(agentType string) string {
	home, _ := os.UserHomeDir()
	switch agentType {
	case agent.TypeClaude:
		return filepath.Join(home, ".claude")
	case agent.TypeCodex:
		return filepath.Join(home, ".codex")
	}
	return ""
}

// loginStatus 只看本機檔案與 API key，不啟動 CLI。macOS 的 Claude 登入在鑰匙圈，看不到就回 unknown。
func loginStatus(agentType string, acc *agent.Account, dir string) string {
	switch agentType {
	case agent.TypeClaude:
		if acc.Lookup("ANTHROPIC_API_KEY", nil) != "" || acc.Lookup("ANTHROPIC_AUTH_TOKEN", nil) != "" {
			return "yes"
		}
		if _, err := os.Stat(filepath.Join(dir, ".credentials.json")); err == nil {
			return "yes"
		}
		if runtime.GOOS == "darwin" {
			return "unknown"
		}
		return "no"
	case agent.TypeCodex:
		if acc.Lookup("CODEX_API_KEY", nil) != "" {
			return "yes"
		}
		if _, err := os.Stat(filepath.Join(dir, "auth.json")); err == nil {
			return "yes"
		}
		return "no"
	}
	return "unknown"
}

func (h *AgentProfileHandler) describe(def agent.AccountDef) agentProfileJSON {
	out := agentProfileJSON{AgentType: def.Agent, Name: def.Name, Label: def.Label, Source: agent.AccountSourceSettings, EnvKeys: []string{}, Unset: []string{}}
	if def.FromConfig {
		out.Source = agent.AccountSourceConfig
	}
	for k := range def.Env {
		out.EnvKeys = append(out.EnvKeys, k)
	}
	sort.Strings(out.EnvKeys)
	out.Unset = append(out.Unset, def.Unset...)
	n, err := h.db.CountSessionsUsingProfile(def.Agent, def.Name)
	if err == nil {
		out.SessionsUsing = n
	}
	acc, err := def.Resolve("")
	if err != nil {
		out.Error = err.Error()
		out.Login = "unknown"
		return out
	}
	dir := acc.Lookup(agent.ConfigDirKey(def.Agent), func(string) string { return "" })
	if dir == "" {
		dir = defaultConfigDir(def.Agent)
	}
	out.ConfigDir = dir
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		out.DirExists = true
	}
	out.Login = loginStatus(def.Agent, acc, dir)
	return out
}

// List GET /agent-profiles
func (h *AgentProfileHandler) List(c *fiber.Ctx) error {
	if err := forbidAgentCredential(c); err != nil {
		return err
	}
	defs, err := ws.ListAccountDefs()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "讀不到帳號清單"})
	}
	res := agentProfilesResponse{Profiles: []agentProfileJSON{}}
	for _, def := range defs {
		p := h.describe(def)
		p.Default = def.Name == agent.DefaultAccountName(defs, def.Agent)
		res.Profiles = append(res.Profiles, p)
	}
	for _, t := range []string{agent.TypeClaude, agent.TypeCodex} {
		res.Agents = append(res.Agents, agentProfileAgentJSON{AgentType: t, ConfigDirKey: agent.ConfigDirKey(t), AllowedEnv: agent.WebAllowedEnvKeys(t), DefaultDir: defaultConfigDir(t)})
	}
	return c.JSON(res)
}

type agentProfileBody struct {
	Label     string   `json:"label"`
	ConfigDir string   `json:"config_dir"`
	Unset     []string `json:"unset"`
	Default   bool     `json:"default"`
	// Env 是要設定的其他變數（新值）；KeepEnv 是沿用舊值的變數名稱。兩者都沒列到的舊變數會被移除。
	Env     map[string]string `json:"env"`
	KeepEnv []string          `json:"keep_env"`
}

// Save PUT /agent-profiles/:agent/:name — 新增或整筆更新設定頁的帳號。
func (h *AgentProfileHandler) Save(c *fiber.Ctx) error {
	if err := forbidAgentCredential(c); err != nil {
		return err
	}
	agentType, name := c.Params("agent"), c.Params("name")
	if !agent.SupportsAccounts(agentType) {
		return c.Status(400).JSON(fiber.Map{"error": agent.ErrAccountsUnsupported.Error()})
	}
	if !agent.ValidAccountName(name) {
		return c.Status(400).JSON(fiber.Map{"error": "帳號名稱只能用小寫英數、_、-，1 到 32 字"})
	}
	var body agentProfileBody
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "無效的帳號資料"})
	}
	defs, err := ws.ListAccountDefs()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "讀不到帳號清單"})
	}
	old, exists := agent.FindAccountDef(defs, agentType, name)
	if exists && old.FromConfig {
		return c.Status(409).JSON(fiber.Map{"error": "這個帳號寫在 config.yaml，請在伺服器上改"})
	}
	allowed := map[string]bool{}
	for _, k := range agent.WebAllowedEnvKeys(agentType) {
		allowed[k] = true
	}
	dirKey := agent.ConfigDirKey(agentType)
	env := map[string]string{}
	if dir := strings.TrimSpace(body.ConfigDir); dir != "" {
		env[dirKey] = dir
	}
	for k, v := range body.Env {
		if k == dirKey {
			continue
		}
		if !allowed[k] {
			return c.Status(400).JSON(fiber.Map{"error": "網頁上不能設定 " + k + "，這個變數只能寫在 config.yaml"})
		}
		if v = strings.TrimSpace(v); v != "" {
			env[k] = v
		}
	}
	for _, k := range body.KeepEnv {
		if _, set := env[k]; set || k == dirKey {
			continue
		}
		if v, ok := old.Env[k]; ok && exists {
			env[k] = v
		}
	}
	label := strings.TrimSpace(body.Label)
	if len([]rune(label)) > 40 {
		return c.Status(400).JSON(fiber.Map{"error": "顯示名稱最多 40 字"})
	}
	def := agent.AccountDef{Agent: agentType, Name: name, Label: label, Env: env, Unset: body.Unset, Default: body.Default}
	if _, err := def.Resolve(""); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.db.SaveAgentProfile(db.AgentProfile{AgentType: agentType, Name: name, Label: label, Env: env, Unset: def.Unset, IsDefault: body.Default}); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "帳號未儲存"})
	}
	return h.List(c)
}

// Delete DELETE /agent-profiles/:agent/:name
func (h *AgentProfileHandler) Delete(c *fiber.Ctx) error {
	if err := forbidAgentCredential(c); err != nil {
		return err
	}
	agentType, name := c.Params("agent"), c.Params("name")
	defs, err := ws.ListAccountDefs()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "讀不到帳號清單"})
	}
	old, exists := agent.FindAccountDef(defs, agentType, name)
	if !exists {
		return c.Status(404).JSON(fiber.Map{"error": "找不到這個帳號"})
	}
	if old.FromConfig {
		return c.Status(409).JSON(fiber.Map{"error": "這個帳號寫在 config.yaml，請在伺服器上刪"})
	}
	if err := h.db.DeleteAgentProfile(agentType, name); err != nil {
		if errors.Is(err, db.ErrAgentProfileInUse) {
			return c.Status(409).JSON(fiber.Map{"error": "還有會話在用這個帳號，先把它們切到別的帳號再刪"})
		}
		return c.Status(500).JSON(fiber.Map{"error": "帳號未刪除"})
	}
	return h.List(c)
}

// ChangeLaunch POST /sessions/:id/launch — 切換既有會話的帳號與工作目錄，下一回合生效。
func (h *AgentProfileHandler) ChangeLaunch(c *fiber.Ctx) error {
	if err := forbidAgentCredential(c); err != nil {
		return err
	}
	var body struct {
		Profile string `json:"agent_profile"`
		WorkDir string `json:"work_dir"`
		Carry   bool   `json:"carry"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "無效的啟動設定"})
	}
	res, err := ws.ChangeLaunch(h.db, c.Params("id"), ws.LaunchRequest{Profile: body.Profile, WorkDir: body.WorkDir, Carry: body.Carry})
	if err != nil {
		var le *ws.LaunchError
		if errors.As(err, &le) {
			status := 500
			switch le.Code {
			case "invalid":
				status = 400
			case "busy":
				status = 409
			}
			return c.Status(status).JSON(fiber.Map{"error": le.Msg, "code": le.Code})
		}
		return c.Status(500).JSON(fiber.Map{"error": "無法切換啟動設定"})
	}
	return c.JSON(res)
}
