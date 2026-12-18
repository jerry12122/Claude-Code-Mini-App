package server

import (
	"crypto/subtle"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// newAuthMiddleware 是受保護路由共用的驗證中介層，由 runNormal 原本的內嵌閉包原樣搬出。
// 順序：Telegram session → initData → 訪客 token → mcp_token → 內網 IP 與 web 密碼 session。
// lock 為 nil 時不做 App 鎖定（測試用）。
func newAuthMiddleware(cfg *config.Config, database *db.DB, sessions, telegramSessions *auth.Store, allowedNets []net.IPNet, sessionTTL time.Duration, lock *appLock) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// 即使 no_auth 或非 loopback，也標記 agent 憑證；不可借 UI 路由代答／刪除。
		if cfg.McpToken != "" && subtle.ConstantTimeCompare([]byte(c.Get("Authorization")), []byte("Bearer "+cfg.McpToken)) == 1 {
			c.Locals("mcp_agent", true)
		}
		c.Locals("max_message_bytes", cfg.Server.MaxMessageBytes)
		authorizedNext := func() error {
			if err := readJSONBody(c, cfg.Server.MaxMessageBytes); err != nil {
				return err
			}
			return c.Next()
		}
		if cfg.NoAuth {
			// no_auth 下帶訪客 token 的請求仍須受角色／範圍限制，否則開發時無法驗證訪客模式。
			if t := guestToken(c); t != "" {
				return guestAuth(database, c, t)
			}
			return authorizedNext()
		}

		// Fresh initData is exchanged once; active sessions survive its 24-hour age.
		rawTGToken := api.SessionToken(c)
		tgToken := strings.Clone(strings.TrimPrefix(rawTGToken, "tg_"))
		if valid, userID := telegramSessions.Validate(tgToken); valid {
			allowed, err := database.IsUserAllowed(userID)
			if err != nil {
				return fiber.ErrInternalServerError
			}
			if !allowed {
				telegramSessions.Delete(tgToken)
				return fiber.ErrForbidden
			}
			if !telegramSessions.Refresh(tgToken) {
				return fiber.ErrUnauthorized
			}
			expiry, revoked, _ := telegramSessions.Lifetime(tgToken)
			c.Locals("tg_id", userID)
			c.Locals("auth_expires", expiry)
			c.Locals("auth_revoked", revoked)
			c.Locals("auth_refresh_interval", max(time.Millisecond, min(sessionTTL/3, 30*time.Second)))
			c.Locals("auth_refresh", func() bool {
				allowed, err := database.IsUserAllowed(userID)
				return err == nil && allowed && telegramSessions.Refresh(tgToken)
			})
			if lock != nil {
				if blocked, err := lock.guard(c, telegramSessions, tgToken); blocked {
					return err
				}
			}
			return authorizedNext()
		}

		if strings.HasPrefix(rawTGToken, "tg_") {
			return fiber.ErrUnauthorized
		}

		// bot_token 為空時簽章金鑰是公開可算的（HMAC-SHA256(WebAppData, "")），
		// 偽造的 initData 會通過 tg.Verify。標頭與查詢參數都當沒有，改走後面的驗證。
		var initData string
		if cfg.BotToken != "" {
			initData = c.Get("X-Telegram-Init-Data")
			if initData == "" {
				initData = c.Query("initData")
			}
		}
		if initData != "" {
			user, err := tg.Verify(initData, cfg.BotToken)
			if err != nil {
				slog.Warn("[auth] TG 驗證失敗", "err", err)
				return c.Status(401).JSON(fiber.Map{"error": "Telegram 驗證失敗"})
			}
			allowed, err := database.IsUserAllowed(user.ID)
			if err != nil {
				return c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
			}
			if !allowed {
				slog.Warn("[auth] 拒絕使用者", "tg_id", user.ID, "username", user.Username)
				return c.Status(403).JSON(fiber.Map{"error": "無存取權限"})
			}
			slog.Debug("[auth] TG 驗證通過", "tg_id", user.ID, "username", user.Username)
			c.Locals("tg_id", user.ID)
			c.Locals("auth_expires", user.AuthDate.Add(tg.MaxInitDataAge))
			if lock != nil {
				if blocked, err := lock.guardInitData(c); blocked {
					return err
				}
			}
			return authorizedNext()
		}

		// 臨時分享的訪客（guest token）：在 TG 驗證之後、內網 IP 檢查之前；訪客來自外網，不受內網限制，
		// 改由 guestAuth 做 token 有效性（撤銷／到期）與路由範圍檢查。
		if t := guestToken(c); t != "" {
			return guestAuth(database, c, t)
		}

		if cfg.McpToken != "" {
			if h := c.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
				token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
				if subtle.ConstantTimeCompare([]byte(token), []byte(cfg.McpToken)) == 1 {
					c.Locals("mcp_agent", true)
					return authorizedNext()
				}
			}
		}

		ip := auth.RealIP(c)
		if !auth.IsAllowed(ip, allowedNets) {
			slog.Warn("[auth] 拒絕非內網 IP", "ip", ip)
			return c.Status(403).JSON(fiber.Map{"error": "僅允許內網存取"})
		}

		token := api.SessionToken(c)
		ok, webTgID := sessions.Validate(token)
		if !ok {
			return c.Status(401).JSON(fiber.Map{"error": "請先登入"})
		}
		expiry, revoked, valid := sessions.Lifetime(token)
		if !valid {
			return c.SendStatus(fiber.StatusUnauthorized)
		}
		c.Locals("auth_expires", expiry)
		c.Locals("auth_revoked", revoked)
		if webTgID != 0 {
			c.Locals("tg_id", webTgID)
		}
		if lock != nil {
			if blocked, err := lock.guard(c, sessions, token); blocked {
				return err
			}
		}

		return authorizedNext()
	}
}
