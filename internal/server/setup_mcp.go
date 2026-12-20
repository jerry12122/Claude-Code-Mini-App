package server

import (
	"fmt"
	"os"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	mymcp "github.com/jerry12122/Claude-Code-Mini-App/internal/mcp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/mcpinstall"
)

// setupMCPTarget 是 GET /setup/mcp-targets 的一列：agent、預設設定檔位置，以及裡面是否已經有 miniapp。
type setupMCPTarget struct {
	Agent     string `json:"agent"`
	Label     string `json:"label"`
	Path      string `json:"path"`
	Installed bool   `json:"installed"`
	Error     string `json:"error,omitempty"`
}

// setupMCPResult 是安裝到單一 agent 的結果。不含 token。
type setupMCPResult struct {
	Agent    string `json:"agent"`
	Label    string `json:"label"`
	Path     string `json:"path,omitempty"`
	OK       bool   `json:"ok"`
	Replaced bool   `json:"replaced,omitempty"`
	Error    string `json:"error,omitempty"`
}

func setupMCPTargets(env mcpinstall.Env) ([]setupMCPTarget, error) {
	targets, err := mcpinstall.Targets(env)
	if err != nil {
		return nil, err
	}
	out := make([]setupMCPTarget, 0, len(targets))
	for _, t := range targets {
		row := setupMCPTarget{Agent: t.Agent, Label: t.Label, Path: t.Path}
		ok, err := mcpinstall.Installed(t)
		if err != nil {
			row.Error = "設定檔無法解析，安裝時不會修改它"
		}
		row.Installed = ok
		out = append(out, row)
	}
	return out, nil
}

func handleSetupMCPTargets(env mcpinstall.Env) fiber.Handler {
	return func(c *fiber.Ctx) error {
		rows, err := setupMCPTargets(env)
		if err != nil {
			return setupJSON(c, 500, "mcp_targets_failed", "", err.Error())
		}
		return c.JSON(fiber.Map{"targets": rows, "server_name": mcpinstall.ServerName})
	}
}

// setupMCPEnvWithDirs 讓精靈上指定的 Claude、Codex 設定資料夾優先於伺服器環境變數，
// MCP 才會裝到使用者在第一頁選的位置。dirs 已經過 setupAgentConfigDirs 驗證與展開。
func setupMCPEnvWithDirs(env mcpinstall.Env, dirs map[string]string) mcpinstall.Env {
	if len(dirs) == 0 {
		return env
	}
	base := env
	env.Getenv = func(key string) string {
		for agentType, dir := range dirs {
			if agent.ConfigDirKey(agentType) == key && dir != "" {
				return dir
			}
		}
		if base.Getenv != nil {
			return base.Getenv(key)
		}
		return os.Getenv(key)
	}
	return env
}

// validateSetupMCP 檢查 MCP 步驟的輸入：要安裝時至少選一個 agent，且不能重複或不認得。
func validateSetupMCP(in config.SetupMCP) *config.FieldError {
	if !in.Install {
		return nil
	}
	if len(in.Agents) == 0 {
		return &config.FieldError{Field: "mcp.agents", Message: "要安裝 MCP 時至少選一個 agent"}
	}
	seen := map[string]bool{}
	for _, a := range in.Agents {
		if !mcpinstall.Known(a) {
			return &config.FieldError{Field: "mcp.agents", Message: fmt.Sprintf("不支援的 agent：%q", a)}
		}
		if seen[a] {
			return &config.FieldError{Field: "mcp.agents", Message: fmt.Sprintf("agent 重複：%q", a)}
		}
		seen[a] = true
	}
	return nil
}

// installSetupMCP 在 config.yaml 寫好之後、正常模式啟動之前執行：
// 開資料庫，替每個選到的 agent 各產生一把 token（之後可在設定 → MCP 個別撤銷），
// 把連線寫進那個 agent 的設定檔；至少一個成功才打開 MCP 服務。寫檔失敗的 token 會刪掉。
// 失敗不影響首次設定本身，結果逐一回報。
func installSetupMCP(dbPath string, port int, agents []string, env mcpinstall.Env) []setupMCPResult {
	results := make([]setupMCPResult, 0, len(agents))
	fail := func(msg string) []setupMCPResult {
		for _, a := range agents {
			r := setupMCPResult{Agent: a, Label: a, Error: msg}
			if t, err := mcpinstall.TargetFor(a, env); err == nil {
				r.Label, r.Path = t.Label, t.Path
			}
			results = append(results, r)
		}
		return results
	}
	database, err := db.Open(dbPath)
	if err != nil {
		return fail("無法開啟資料庫，MCP 沒有安裝：" + err.Error())
	}
	defer database.Close()

	url := fmt.Sprintf("http://127.0.0.1:%d/mcp", port)
	anyOK := false
	for _, a := range agents {
		t, err := mcpinstall.TargetFor(a, env)
		if err != nil {
			results = append(results, setupMCPResult{Agent: a, Label: a, Error: err.Error()})
			continue
		}
		r := setupMCPResult{Agent: a, Label: t.Label, Path: t.Path}
		secret, tok, err := newMCPToken(database, "安裝精靈："+t.Label)
		if err != nil {
			r.Error = "無法產生 token：" + err.Error()
			results = append(results, r)
			continue
		}
		replaced, err := mcpinstall.Install(t, url, secret)
		if err != nil {
			r.Error = strings.ReplaceAll(err.Error(), secret, "")
			if _, derr := database.DeleteMCPToken(tok.ID); derr != nil {
				r.Error += "（token 也沒刪掉，請到設定 → MCP 撤銷「" + tok.Name + "」）"
			}
			results = append(results, r)
			continue
		}
		r.OK, r.Replaced = true, replaced
		anyOK = true
		results = append(results, r)
	}
	if !anyOK {
		return results
	}
	s, stored, err := database.GetMCPSettings()
	if err != nil || !stored || s.MaxHops < db.MCPMaxHopsMin || s.MaxHops > db.MCPMaxHopsMax {
		s.MaxHops = mymcp.DefaultMaxHops
	}
	s.Enabled = true
	if err := database.PutMCPSettings(s); err != nil {
		for i := range results {
			if results[i].OK {
				results[i].OK = false
				results[i].Error = "設定檔已寫入，但 MCP 服務沒有打開，請到設定 → MCP 開啟：" + err.Error()
			}
		}
	}
	return results
}
