package server

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

const (
	mcpTokenNameMax = 40
	mcpTokensMax    = 20
)

// registerMCPSettings 掛設定頁「MCP」分頁的 API。全部只限擁有者；帶 MCP token 的請求不能改自己的權限。
// 打開服務與產生 token 要輸入網頁密碼（與鎖定共用錯誤次數）；關閉、撤銷、改跳數往安全方向，不必密碼。
func registerMCPSettings(app *fiber.App, authMiddleware, passwordLimit fiber.Handler, cfg *config.Config, lock *appLock, rt *mcpRuntime) {
	h := &mcpSettingsHandler{cfg: cfg, lock: lock, rt: rt}
	app.Get("/settings/mcp", authMiddleware, settingsOwnerOnly, h.get)
	app.Put("/settings/mcp", smallJSONBody, passwordLimit, authMiddleware, settingsOwnerOnly, h.put)
	app.Post("/settings/mcp/tokens", smallJSONBody, passwordLimit, authMiddleware, settingsOwnerOnly, h.createToken)
	app.Delete("/settings/mcp/tokens/:id", authMiddleware, settingsOwnerOnly, h.revokeToken)
}

type mcpSettingsHandler struct {
	cfg  *config.Config
	lock *appLock
	rt   *mcpRuntime
}

type mcpTokenJSON struct {
	db.MCPToken
	Source string `json:"source"` // web：設定頁產生；config：config.yaml 的 mcp_token（唯讀）
}

func (h *mcpSettingsHandler) get(c *fiber.Ctx) error {
	if err := h.ownerOnly(c); err != nil {
		return err
	}
	c.Set("Cache-Control", "no-store")
	list, err := h.rt.db.ListMCPTokens()
	if err != nil {
		return fiber.ErrInternalServerError
	}
	tokens := make([]mcpTokenJSON, 0, len(list)+1)
	if h.rt.configToken != "" {
		last4 := h.rt.configToken
		if utf8.RuneCountInString(last4) > 4 {
			r := []rune(last4)
			last4 = string(r[len(r)-4:])
		}
		tokens = append(tokens, mcpTokenJSON{MCPToken: db.MCPToken{ID: "config", Name: "config.yaml", Last4: last4}, Source: "config"})
	}
	for _, t := range list {
		tokens = append(tokens, mcpTokenJSON{MCPToken: t, Source: "web"})
	}
	available, reason := h.passwordAvailable()
	s := h.rt.current()
	body := fiber.Map{
		"enabled":           s.Enabled,
		"forcedByConfig":    h.rt.forcedByConfig(),
		"maxHops":           s.MaxHops,
		"maxHopsMin":        db.MCPMaxHopsMin,
		"maxHopsMax":        db.MCPMaxHopsMax,
		"path":              "/mcp",
		"tokens":            tokens,
		"passwordAvailable": available,
	}
	if reason != "" {
		body["reason"] = reason
	}
	return c.JSON(body)
}

func (h *mcpSettingsHandler) put(c *fiber.Ctx) error {
	if err := h.ownerOnly(c); err != nil {
		return err
	}
	var body struct {
		Enabled  *bool  `json:"enabled"`
		MaxHops  *int   `json:"maxHops"`
		Password string `json:"password"`
	}
	if err := readPasswordBody(c, &body); err != nil {
		return err
	}
	prev := h.rt.current()
	next := db.MCPSettings{Enabled: prev.Enabled, MaxHops: prev.MaxHops}
	if h.rt.forcedByConfig() {
		// 服務由 config 強制開著時，資料庫的開關保持原值，網頁不能關。
		s, _, err := h.rt.db.GetMCPSettings()
		if err != nil {
			return fiber.ErrInternalServerError
		}
		next.Enabled = s.Enabled
		if body.Enabled != nil && !*body.Enabled {
			return c.Status(409).JSON(fiber.Map{"error": "config.yaml 設了 mcp_token，要關閉請先從 config.yaml 拿掉再重啟", "code": "mcp_forced_by_config"})
		}
	} else if body.Enabled != nil {
		next.Enabled = *body.Enabled
	}
	if body.MaxHops != nil {
		next.MaxHops = *body.MaxHops
	}
	if err := next.Validate(); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	turningOn := next.Enabled && !prev.Enabled
	if turningOn {
		if passed, err := h.checkPassword(c, body.Password); !passed {
			return err
		}
	}
	if err := h.rt.save(next); err != nil {
		if errors.Is(err, db.ErrMCPMaxHops) {
			return c.Status(400).JSON(fiber.Map{"error": err.Error()})
		}
		return fiber.ErrInternalServerError
	}
	if turningOn {
		h.notify(c, "🔌 miniapp 的 MCP 服務已開啟。不是你做的話，請到設定「MCP」關閉並撤銷 token。")
	} else if prev.Enabled && !h.rt.enabled() {
		h.notify(c, "miniapp 的 MCP 服務已關閉。")
	}
	return h.get(c)
}

func (h *mcpSettingsHandler) createToken(c *fiber.Ctx) error {
	if err := h.ownerOnly(c); err != nil {
		return err
	}
	c.Set("Cache-Control", "no-store")
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := readPasswordBody(c, &body); err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || utf8.RuneCountInString(name) > mcpTokenNameMax || strings.ContainsAny(name, "\r\n\t") {
		return c.Status(400).JSON(fiber.Map{"error": fmt.Sprintf("名稱要 1 到 %d 個字", mcpTokenNameMax)})
	}
	list, err := h.rt.db.ListMCPTokens()
	if err != nil {
		return fiber.ErrInternalServerError
	}
	if len(list) >= mcpTokensMax {
		return c.Status(400).JSON(fiber.Map{"error": fmt.Sprintf("最多 %d 把 token，請先撤銷不用的", mcpTokensMax)})
	}
	for _, t := range list {
		if strings.EqualFold(t.Name, name) {
			return c.Status(409).JSON(fiber.Map{"error": "已經有同名的 token"})
		}
	}
	if passed, err := h.checkPassword(c, body.Password); !passed {
		return err
	}
	secret, t, err := h.rt.createToken(name)
	if err != nil {
		return fiber.ErrInternalServerError
	}
	h.notify(c, fmt.Sprintf("🔑 已產生 MCP token「%s」（末 4 碼 %s）。不是你做的話，請到設定「MCP」撤銷。", t.Name, t.Last4))
	return c.Status(201).JSON(fiber.Map{"token": mcpTokenJSON{MCPToken: t, Source: "web"}, "secret": secret})
}

func (h *mcpSettingsHandler) revokeToken(c *fiber.Ctx) error {
	if err := h.ownerOnly(c); err != nil {
		return err
	}
	id := c.Params("id")
	if id == "config" {
		return c.Status(409).JSON(fiber.Map{"error": "這把 token 寫在 config.yaml，要撤銷請從 config.yaml 拿掉再重啟", "code": "mcp_forced_by_config"})
	}
	ok, err := h.rt.revokeToken(id)
	if err != nil {
		return fiber.ErrInternalServerError
	}
	if !ok {
		return fiber.ErrNotFound
	}
	h.notify(c, "已撤銷一把 MCP token。")
	return c.SendStatus(fiber.StatusNoContent)
}

// ownerOnly：no_auth 下沒有登入可驗，所有人都是擁有者；否則要是有效的擁有者登入（不是訪客），
// 而且寫入只收明確的 Bearer，避免跨站表單觸發。
func (h *mcpSettingsHandler) ownerOnly(c *fiber.Ctx) error {
	if c.Locals("share_id") != nil {
		return fiber.ErrForbidden
	}
	if h.cfg.NoAuth {
		return nil
	}
	if _, _, ok := owner(c); !ok {
		return fiber.ErrForbidden
	}
	if c.Method() != fiber.MethodGet {
		return requireBearer(c)
	}
	return nil
}

// passwordAvailable：沒有網頁密碼就沒辦法確認是本人，不能開 MCP 或產生 token。no_auth 下不需要。
func (h *mcpSettingsHandler) passwordAvailable() (bool, string) {
	if h.cfg.NoAuth {
		return true, ""
	}
	if !h.lock.password.hasPassword() {
		return false, "要先在「帳號」設定網頁密碼，才能開啟 MCP 或產生 token"
	}
	return true, ""
}

// checkPassword 驗網頁密碼。passed=false 時回應已寫好，呼叫端直接 return err。
func (h *mcpSettingsHandler) checkPassword(c *fiber.Ctx, password string) (passed bool, err error) {
	if h.cfg.NoAuth {
		return true, nil
	}
	if available, reason := h.passwordAvailable(); !available {
		return false, c.Status(400).JSON(fiber.Map{"error": reason, "code": "password_unavailable"})
	}
	if password == "" || len(password) > 72 {
		return false, c.Status(400).JSON(fiber.Map{"error": "請輸入目前的網頁密碼", "code": "password_required"})
	}
	store, token, _ := owner(c)
	return h.lock.checkPassword(c, store, token, password)
}

func (h *mcpSettingsHandler) notify(c *fiber.Ctx, text string) {
	tgID, _ := c.Locals("tg_id").(int64)
	h.lock.notify(tgID, text)
}
