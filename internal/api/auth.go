package api

import (
	"log/slog"
	"net"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/version"
)

// AuthHandler 處理 web 密碼登入、Telegram 換 token、登出與 /config。
// cfg 以指標持有：密碼變更會改寫 cfg.Web.PasswordHash，這裡每次都讀當下的值。
type AuthHandler struct {
	cfg              *config.Config
	db               *db.DB
	sessions         *auth.Store
	telegramSessions *auth.Store
	allowedNets      []net.IPNet
	// checkPassword 驗密碼，通過後在同一把鎖內呼叫 issue 發 token（server 接 webPassword.login）。
	checkPassword func(password string, issue func() error) (bool, error)
	// TelegramStartsLocked 回答 Mini App 新換到的登入是否要從鎖住開始（App 鎖定）；nil 表示不鎖。
	TelegramStartsLocked func(tgID int64) bool
	// DefaultNotifyTgID 是設定頁可改的網頁登入預設通知對象；nil 時用 config 的 web.default_notify_tg_id。
	DefaultNotifyTgID func() int64
}

func NewAuthHandler(cfg *config.Config, database *db.DB, sessions, telegramSessions *auth.Store, allowedNets []net.IPNet, checkPassword func(string, func() error) (bool, error)) *AuthHandler {
	return &AuthHandler{
		cfg:              cfg,
		db:               database,
		sessions:         sessions,
		telegramSessions: telegramSessions,
		allowedNets:      allowedNets,
		checkPassword:    checkPassword,
	}
}

// SessionToken 依序從 Authorization Bearer、?token=、session_token cookie 取登入 token。
func SessionToken(c *fiber.Ctx) string {
	if h := c.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	if t := c.Query("token"); t != "" {
		return t
	}
	return c.Cookies("session_token")
}

// Robots 爬蟲排除協議：全面禁止檢索。
func Robots(c *fiber.Ctx) error {
	c.Set(fiber.HeaderContentType, "text/plain; charset=utf-8")
	return c.SendString("User-agent: *\nDisallow: /\n")
}

// SetupNotNeeded 是正常模式的 /setup/status：前端啟動時先問要不要進設定精靈，正常模式一律不用。
func SetupNotNeeded(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"needs_setup": false})
}

func (h *AuthHandler) Login(c *fiber.Ctx) error {
	cfg := h.cfg
	if cfg.NoAuth {
		return c.Status(400).JSON(fiber.Map{"error": "no_auth 模式下不需登入"})
	}
	if cfg.Web.PasswordHash == "" {
		return c.Status(400).JSON(fiber.Map{"error": "伺服器未設定 web 密碼"})
	}

	ip := auth.RealIP(c)
	if !auth.IsAllowed(ip, h.allowedNets) {
		slog.Warn("[auth] 拒絕登入請求，非內網 IP", "ip", ip)
		return c.Status(403).JSON(fiber.Map{"error": "僅允許內網存取"})
	}

	var body struct {
		Password string `json:"password"`
		TgUserID int64  `json:"tg_user_id"`
	}
	if err := c.BodyParser(&body); err != nil || body.Password == "" {
		return c.Status(400).JSON(fiber.Map{"error": "請提供 password 欄位"})
	}
	if len(body.Password) > 72 {
		return c.Status(400).JSON(fiber.Map{"error": "密碼不可超過 72 個 UTF-8 位元組"})
	}
	valid, loginErr := h.checkPassword(body.Password, func() error {
		bindTgID, responded, err := h.loginNotifyTgID(c, body.TgUserID)
		if responded {
			return err
		}
		token, err := h.sessions.Create(bindTgID)
		if err != nil {
			return c.Status(500).JSON(fiber.Map{"error": "無法建立 session"})
		}
		slog.Info("[auth] Web 登入成功", "ip", ip)
		return c.JSON(fiber.Map{"ok": true, "token": token})
	})
	if !valid {
		slog.Warn("[auth] Web 密碼錯誤", "ip", ip)
		return c.Status(401).JSON(fiber.Map{"error": "密碼錯誤"})
	}
	return loginErr
}

// loginNotifyTgID 決定 web 登入要綁哪個 Telegram 使用者收通知。
// responded 為 true 代表已寫出錯誤回應，呼叫端直接回傳 err。
func (h *AuthHandler) loginNotifyTgID(c *fiber.Ctx, requested int64) (bindTgID int64, responded bool, err error) {
	defaultID := h.cfg.Web.DefaultNotifyTgID
	if h.DefaultNotifyTgID != nil {
		defaultID = h.DefaultNotifyTgID()
	}
	if requested != 0 {
		allowed, dbErr := h.db.IsUserAllowed(requested)
		if dbErr != nil {
			return 0, true, c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
		}
		if !allowed {
			slog.Warn("[auth] Web 登入拒絕：不在白名單", "tg_user_id", requested)
			return 0, true, c.Status(403).JSON(fiber.Map{"error": "tg_user_id 不在白名單內"})
		}
		return requested, false, nil
	}
	if defaultID != 0 {
		ok, dbErr := h.db.IsUserAllowed(defaultID)
		if dbErr != nil {
			return 0, true, c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
		}
		if ok {
			bindTgID = defaultID
		} else {
			slog.Warn("[auth] 預設通知對象不在白名單，略過", "tg_id", defaultID)
		}
	}
	if bindTgID == 0 {
		autoID, dbErr := h.db.DefaultNotifyTgIDIfSingle()
		if dbErr != nil {
			return 0, true, c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
		}
		bindTgID = autoID
	}
	return bindTgID, false, nil
}

func (h *AuthHandler) Telegram(c *fiber.Ctx) error {
	if h.cfg.NoAuth {
		return c.JSON(fiber.Map{"token": "tg_no_auth"})
	}
	user, err := tg.Verify(c.Get("X-Telegram-Init-Data"), h.cfg.BotToken)
	if err != nil {
		return c.Status(401).JSON(fiber.Map{"error": "登入已失效，請重新開啟 Mini App；草稿會保留", "code": "telegram_auth_expired"})
	}
	allowed, err := h.db.IsUserAllowed(user.ID)
	if err != nil {
		return fiber.ErrInternalServerError
	}
	if !allowed {
		return fiber.ErrForbidden
	}
	token, err := h.telegramSessions.Create(user.ID)
	if err != nil {
		return fiber.ErrInternalServerError
	}
	// 開啟 App 鎖定時，重開 Mini App 不能拿到一個沒鎖的新登入（寬限期內除外）。
	locked := h.TelegramStartsLocked != nil && h.TelegramStartsLocked(user.ID)
	if locked {
		h.telegramSessions.Lock(token)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"token": "tg_" + token, "locked": locked})
}

func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	token := SessionToken(c)
	if token != "" {
		h.sessions.Delete(token)
		h.telegramSessions.Delete(strings.TrimPrefix(token, "tg_"))
	}
	c.Cookie(&fiber.Cookie{
		Name:     "session_token",
		Value:    "",
		MaxAge:   -1,
		HTTPOnly: true,
		SameSite: "Strict",
	})
	return c.JSON(fiber.Map{"ok": true})
}

// Config 回前端需要的伺服器設定；password_change 只對有效的 web 密碼 session 開放。
func (h *AuthHandler) Config(c *fiber.Ctx) error {
	cfg := h.cfg
	web, _ := h.sessions.Validate(strings.TrimPrefix(c.Get("Authorization"), "Bearer "))
	return c.JSON(fiber.Map{"password_change": !cfg.NoAuth && strings.HasPrefix(c.Get("Authorization"), "Bearer ") && web, "shell_enabled": cfg.Shell.Enabled, "max_message_bytes": cfg.Server.MaxMessageBytes, "version": version.Version, "sha": version.Revision()})
}
