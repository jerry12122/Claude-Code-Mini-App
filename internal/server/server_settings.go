package server

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/clicheck"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/sysenv"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// registerServerSettings 掛設定頁「伺服器」分頁：只讀顯示 config.yaml 裡會開放伺服器權限、或改錯會把自己鎖在外面的設定，
// 以及兩個不吃使用者輸入的動作：檢查 agent CLI、重新載入環境變數（Windows）。
// 這些設定刻意不給網頁改：從網頁改 Shell、IP 範圍或執行檔路徑，等於從網頁在伺服器上開權限或跑任意程式。
func registerServerSettings(app *fiber.App, authMiddleware fiber.Handler, cfg *config.Config) {
	h := &serverSettingsHandler{cfg: cfg, check: clicheck.Check, reload: reloadSystemEnv}
	app.Get("/settings/server", authMiddleware, settingsOwnerOnly, h.get)
	app.Get("/settings/server/cli", authMiddleware, settingsOwnerOnly, h.cli)
	app.Post("/settings/server/reload-env", authMiddleware, settingsOwnerOnly, h.reloadEnv)
}

type serverSettingsHandler struct {
	cfg    *config.Config
	check  func(context.Context) []clicheck.Tool
	reload func() ([]string, error)
}

func (h *serverSettingsHandler) get(c *fiber.Ctx) error {
	if c.Locals("share_id") != nil {
		return fiber.ErrForbidden
	}
	cfg := h.cfg
	allowed := cfg.Shell.AllowedCommands
	if allowed == nil {
		allowed = []string{}
	}
	pmDir, pmFound := ws.PMSkillDir()
	return c.JSON(fiber.Map{
		"noAuth":         cfg.NoAuth,
		"botConfigured":  cfg.BotToken != "",
		"allowedCidrs":   nonNil(cfg.Web.AllowedCIDRs),
		"trustedProxies": nonNil(cfg.Web.TrustedProxies),
		"yourIp":         auth.RealIP(c),
		"shell": fiber.Map{
			"enabled":         cfg.Shell.Enabled,
			"timeout":         cfg.Shell.Timeout,
			"maxOutputBytes":  cfg.Shell.MaxOutputBytes,
			"allowedCommands": allowed,
		},
		"maxMessageBytes":       cfg.Server.MaxMessageBytes,
		"telegramClientEnabled": cfg.TelegramClient.Enabled,
		"pmSkillDir":            pmDir,
		"pmSkillFound":          pmFound,
		"envReloadSupported":    sysenv.Supported(),
	})
}

// cli 偵測各 agent CLI 的實際路徑與版本（會執行各 CLI 的 --version，數秒內回來）。
func (h *serverSettingsHandler) cli(c *fiber.Ctx) error {
	if c.Locals("share_id") != nil {
		return fiber.ErrForbidden
	}
	ctx, cancel := context.WithTimeout(c.UserContext(), 15*time.Second)
	defer cancel()
	return c.JSON(fiber.Map{"tools": h.check(ctx)})
}

// reloadEnv 重讀作業系統的環境變數；之後啟動的 agent 與 MCP server 用新的值。只回變數名稱，不回值。
func (h *serverSettingsHandler) reloadEnv(c *fiber.Ctx) error {
	if c.Locals("share_id") != nil {
		return fiber.ErrForbidden
	}
	if !h.cfg.NoAuth {
		if err := requireBearer(c); err != nil {
			return err
		}
	}
	changed, err := h.reload()
	if errors.Is(err, sysenv.ErrUnsupported) {
		return c.Status(409).JSON(fiber.Map{"error": "這個平台要重開 miniapp 才會讀到新的環境變數", "code": "unsupported"})
	}
	if err != nil {
		slog.Warn("[env] 重新載入環境變數失敗", "err", err)
		return c.Status(500).JSON(fiber.Map{"error": "讀取系統環境變數失敗"})
	}
	if changed == nil {
		changed = []string{}
	}
	slog.Info("[env] 已重新載入環境變數", "changed", changed)
	return c.JSON(fiber.Map{"changed": changed})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// reloadSystemEnv 重讀系統環境變數；設定頁或 config.yaml 指定的 agent 設定目錄不被系統的值蓋掉。
func reloadSystemEnv() ([]string, error) {
	changed, err := sysenv.Reload()
	if err != nil {
		return changed, err
	}
	return changed, agent.ReapplyDefaultConfigDirs(changed)
}
