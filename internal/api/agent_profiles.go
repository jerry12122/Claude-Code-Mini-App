package api

import (
	"errors"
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
	// configDirs 是 config.yaml 的 agent_config_dirs（已展開 ~）。
	configDirs map[string]string
}

func NewAgentProfileHandler(database *db.DB, configDirs map[string]string) *AgentProfileHandler {
	return &AgentProfileHandler{db: database, configDirs: configDirs}
}

type agentProfileJSON struct {
	AgentType string   `json:"agent_type"`
	Name      string   `json:"name"`
	Label     string   `json:"label"`
	Default   bool     `json:"default"`
	Source    string   `json:"source"`
	ConfigDir string   `json:"config_dir"`
	EnvKeys   []string `json:"env_keys"`
	Unset     []string `json:"unset"`
	DirExists bool     `json:"dir_exists"`
	Login     string   `json:"login"` // yes／no／unknown
	// Identity 是從登入檔讀到的 email、方案（只給擁有者看，不含 token）。
	Identity      agent.AccountIdentity `json:"identity"`
	SessionsUsing int                   `json:"sessions_using"`
	Error         string                `json:"error,omitempty"`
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
	// DefaultDir 是沒選帳號時實際用的設定目錄；DefaultSource 說它從哪來（settings／config／env／home）。
	DefaultDir    string `json:"default_dir"`
	DefaultSource string `json:"default_source"`
	DefaultExists bool   `json:"default_exists"`
	DefaultLogin  string `json:"default_login"`
	// DefaultIdentity 是伺服器預設登入的 email、方案。
	DefaultIdentity agent.AccountIdentity `json:"default_identity"`
	// AutoDir 是沒指定時自動找到的位置；ConfigYAMLDir、SettingsDir 是 config.yaml、設定頁指定的位置（沒有時為空）。
	AutoDir       string `json:"auto_dir"`
	ConfigYAMLDir string `json:"config_yaml_dir"`
	SettingsDir   string `json:"settings_dir"`
}

// errAgentCredential 表示請求帶的是 MCP 憑證；呼叫端直接 return 它，Fiber 會回 403。
// 不能回傳 c.Status(403).JSON(...)：它成功時是 nil，呼叫端會以為沒被擋，繼續往下改資料。
var errAgentCredential = fiber.NewError(fiber.StatusForbidden, "只有擁有者可以管理 Agent 帳號")

func forbidAgentCredential(c *fiber.Ctx) error {
	if agentCred, _ := c.Locals("mcp_agent").(bool); agentCred {
		return errAgentCredential
	}
	return nil
}

// ApplyAgentConfigDirs 決定每個 agent 的預設設定目錄並套用：設定頁指定 → config.yaml → 自動偵測。
// 啟動時與設定頁改了之後呼叫。
func ApplyAgentConfigDirs(database *db.DB, fromConfig map[string]string) error {
	saved, err := database.GetAgentConfigDirs()
	if err != nil {
		return err
	}
	for _, t := range agent.ConfigDirAgents {
		dir, src := "", agent.ConfigDirSourceSettings
		if v, err := agent.NormalizeConfigDir(saved[t]); err == nil {
			dir = v
		}
		if dir == "" {
			dir, src = fromConfig[t], agent.ConfigDirSourceConfig
		}
		if err := agent.ApplyDefaultConfigDir(t, dir, src); err != nil {
			return err
		}
	}
	return nil
}

func (h *AgentProfileHandler) describeAgent(agentType string, saved map[string]string) agentProfileAgentJSON {
	dir := agent.DefaultConfigDir(agentType)
	auto, _ := agent.AutoConfigDir(agentType)
	return agentProfileAgentJSON{
		AgentType: agentType, ConfigDirKey: agent.ConfigDirKey(agentType), AllowedEnv: agent.WebAllowedEnvKeys(agentType),
		DefaultDir: dir, DefaultSource: agent.DefaultConfigDirSource(agentType), DefaultExists: agent.DirExists(dir),
		DefaultLogin: agent.AccountLoginStatus(agentType, nil), DefaultIdentity: agent.ReadAccountIdentity(agentType, nil), AutoDir: auto,
		ConfigYAMLDir: h.configDirs[agentType], SettingsDir: saved[agentType],
	}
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
	dir := agent.AccountConfigDir(def.Agent, acc)
	out.ConfigDir = dir
	out.DirExists = agent.DirExists(dir)
	out.Login = agent.AccountLoginStatus(def.Agent, acc)
	out.Identity = agent.ReadAccountIdentity(def.Agent, acc)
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
	saved, err := h.db.GetAgentConfigDirs()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "讀不到預設設定目錄"})
	}
	for _, t := range agent.ConfigDirAgents {
		res.Agents = append(res.Agents, h.describeAgent(t, saved))
	}
	return c.JSON(res)
}

// SaveDefaultDir PUT /agent-config-dirs/:agent — 指定沒選帳號時用的設定目錄；dir 為空＝改回自動偵測（或 config.yaml）。
// 指定的資料夾必須已經存在：這裡是讓 miniapp 找到已經登入過的位置，不是建立新帳號（那是「新增帳號」）。
func (h *AgentProfileHandler) SaveDefaultDir(c *fiber.Ctx) error {
	if err := forbidAgentCredential(c); err != nil {
		return err
	}
	agentType := c.Params("agent")
	if !agent.SupportsAccounts(agentType) {
		return c.Status(400).JSON(fiber.Map{"error": agent.ErrAccountsUnsupported.Error()})
	}
	var body struct {
		Dir string `json:"dir"`
	}
	if err := c.BodyParser(&body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "無效的設定目錄"})
	}
	dir, err := agent.NormalizeConfigDir(body.Dir)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	if dir != "" && !agent.DirExists(dir) {
		return c.Status(400).JSON(fiber.Map{"error": "伺服器上找不到這個資料夾：" + dir})
	}
	if err := h.db.SetAgentConfigDir(agentType, dir); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "設定目錄未儲存"})
	}
	if err := ApplyAgentConfigDirs(h.db, h.configDirs); err != nil {
		return c.Status(500).JSON(fiber.Map{"error": "設定目錄已儲存，但套用失敗，重開 miniapp 後生效"})
	}
	return h.List(c)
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

// ChangeLaunch POST /sessions/:id/launch — 切換既有會話的帳號，下一回合生效（額度用完的切換卡用）。
// 工作目錄不能換：舊版的 work_dir 欄位不再接受。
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
		return c.Status(400).JSON(fiber.Map{"error": "無效的切換請求"})
	}
	if strings.TrimSpace(body.WorkDir) != "" {
		return c.Status(400).JSON(fiber.Map{"error": "既有會話不能換工作目錄，請開新會話", "code": "invalid"})
	}
	res, err := ws.ChangeLaunch(h.db, c.Params("id"), ws.LaunchRequest{Profile: body.Profile, Carry: body.Carry})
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
		return c.Status(500).JSON(fiber.Map{"error": "無法切換帳號"})
	}
	return c.JSON(res)
}
