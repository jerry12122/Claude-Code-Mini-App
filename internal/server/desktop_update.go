package server

import (
	"context"
	"log/slog"
	"mime"
	"sync/atomic"

	"github.com/gofiber/fiber/v2"
)

// DesktopUpdater 是桌面自我更新協調器對 HTTP 端公開的操作（實作為 desktopupdate.Manager 的轉接）。
// server 不直接 import desktopupdate，免得純伺服器版連帶編進 Wails updater。
//
// Check／Download／Restart 都可能等網路或 helper，因此 HTTP 端一律在背景呼叫，
// 回應只帶當下快照；前端以 GET status 輪詢後續狀態。忙碌、已 ready 等情況由協調器自己判斷。
type DesktopUpdater interface {
	Snapshot() any
	Check(ctx context.Context) error
	Download(ctx context.Context) error
	Restart(ctx context.Context) error
}

type desktopUpdaterBox struct{ u DesktopUpdater }

var desktopUpdater atomic.Pointer[desktopUpdaterBox]

// SetDesktopUpdater 由桌面端在建立更新協調器後呼叫；傳 nil 表示停用。
// 純伺服器版從不呼叫，/desktop-update/* 一律回 404，前端就只顯示版本通知。
func SetDesktopUpdater(u DesktopUpdater) {
	if u == nil {
		desktopUpdater.Store(nil)
		return
	}
	desktopUpdater.Store(&desktopUpdaterBox{u: u})
}

func currentDesktopUpdater() DesktopUpdater {
	if b := desktopUpdater.Load(); b != nil {
		return b.u
	}
	return nil
}

// registerDesktopUpdateRoutes 讓瀏覽器與 Telegram 的擁有者也能檢查、下載與套用桌面更新。
// 只接受擁有者：訪客（分享連結）與 MCP service token 一律拒絕；訪客本來就被 guestRouteAllowed 擋下，
// 這裡再檢查一次，避免日後放寬訪客路由時意外開放。
func registerDesktopUpdateRoutes(app *fiber.App, authMiddleware fiber.Handler) {
	app.Get("/desktop-update/status", authMiddleware, desktopUpdateOwnerOnly, func(c *fiber.Ctx) error {
		u := currentDesktopUpdater()
		if u == nil {
			return desktopUpdateUnsupported(c)
		}
		c.Set("Cache-Control", "no-store")
		return c.JSON(u.Snapshot())
	})
	app.Post("/desktop-update/:action", authMiddleware, desktopUpdateOwnerOnly, desktopUpdateSameOrigin, func(c *fiber.Ctx) error {
		u := currentDesktopUpdater()
		if u == nil {
			return desktopUpdateUnsupported(c)
		}
		action := c.Params("action")
		var run func(context.Context) error
		switch action {
		case "check":
			run = u.Check
		case "download":
			run = u.Download
		case "restart":
			run = u.Restart
		default:
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "未知的更新動作", "code": "unknown_action"})
		}
		go func() {
			if err := run(context.Background()); err != nil {
				slog.Info("網頁觸發桌面更新: "+action, "error", err)
			}
		}()
		c.Set("Cache-Control", "no-store")
		return c.Status(fiber.StatusAccepted).JSON(u.Snapshot())
	})
}

func desktopUpdateUnsupported(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "主機不是桌面版，無法從這裡更新", "code": "desktop_update_unsupported"})
}

// desktopUpdateOwnerOnly 拒絕訪客與 MCP agent；其餘已通過 authMiddleware 的請求即為擁有者（Web 密碼或 TG 白名單）。
func desktopUpdateOwnerOnly(c *fiber.Ctx) error {
	if agent, _ := c.Locals("mcp_agent").(bool); agent {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "agent 不能操作桌面更新", "code": "forbidden"})
	}
	if c.Locals("share_id") != nil {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "訪客不能操作桌面更新", "code": "forbidden"})
	}
	return c.Next()
}

// sameOrigin 判斷請求是否來自自己的頁面。Sec-Fetch-Site 由瀏覽器填、網頁改不了，優先採用：
// HTTPS 在前面的代理結束時，伺服器不一定知道外面是 https，只比對 Origin 會誤擋。
func sameOrigin(c *fiber.Ctx) bool {
	switch c.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "cross-site":
		return false
	}
	origin := c.Get("Origin")
	return origin == "" || origin == c.Protocol()+"://"+c.Get("Host")
}

// desktopUpdateSameOrigin 擋跨站請求：登入狀態可能放在 cookie，所以寫入動作要求同源與 JSON，
// 跨站表單無法在沒有預檢的情況下送出 application/json。
func desktopUpdateSameOrigin(c *fiber.Ctx) error {
	if !sameOrigin(c) {
		return c.SendStatus(fiber.StatusForbidden)
	}
	mediaType, _, err := mime.ParseMediaType(c.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return c.SendStatus(fiber.StatusUnsupportedMediaType)
	}
	return c.Next()
}
