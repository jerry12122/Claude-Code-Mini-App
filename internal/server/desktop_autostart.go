package server

import (
	"errors"
	"sync/atomic"

	"github.com/gofiber/fiber/v2"
)

// DesktopAutostart 是桌面開機啟動對 HTTP 端公開的操作。
// server 不直接讀寫登錄檔，純伺服器版從不註冊，/desktop-autostart 一律回 404。
type DesktopAutostart interface {
	Status() (any, error)
	Set(enabled bool) (any, error)
}

type desktopAutostartBox struct{ a DesktopAutostart }

var desktopAutostart atomic.Pointer[desktopAutostartBox]

// SetDesktopAutostart 由桌面端在啟動時呼叫；傳 nil 表示停用。
func SetDesktopAutostart(a DesktopAutostart) {
	if a == nil {
		desktopAutostart.Store(nil)
		return
	}
	desktopAutostart.Store(&desktopAutostartBox{a: a})
}

func currentDesktopAutostart() DesktopAutostart {
	if b := desktopAutostart.Load(); b != nil {
		return b.a
	}
	return nil
}

// registerDesktopAutostartRoutes 讓擁有者讀寫這台電腦的開機啟動。規則與 /desktop-update/* 相同。
func registerDesktopAutostartRoutes(app *fiber.App, authMiddleware fiber.Handler) {
	app.Get("/desktop-autostart", authMiddleware, desktopUpdateOwnerOnly, desktopAutostartGet)
	app.Put("/desktop-autostart", authMiddleware, desktopUpdateOwnerOnly, desktopUpdateSameOrigin, desktopAutostartPut)
}

func desktopAutostartGet(c *fiber.Ctx) error {
	a := currentDesktopAutostart()
	if a == nil {
		return desktopAutostartUnsupported(c)
	}
	snap, err := a.Status()
	if err != nil {
		return desktopAutostartFailed(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(snap)
}

func desktopAutostartPut(c *fiber.Ctx) error {
	a := currentDesktopAutostart()
	if a == nil {
		return desktopAutostartUnsupported(c)
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.BodyParser(&body); err != nil || body.Enabled == nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "需要 enabled 布林值", "code": "invalid_body"})
	}
	snap, err := a.Set(*body.Enabled)
	if err != nil {
		return desktopAutostartFailed(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(snap)
}

func desktopAutostartUnsupported(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "主機不是桌面版，無法設定開機自動啟動", "code": "desktop_autostart_unsupported"})
}

func desktopAutostartFailed(c *fiber.Ctx, err error) error {
	c.Set("Cache-Control", "no-store")
	code := "desktop_autostart_failed"
	status := fiber.StatusInternalServerError
	if errors.Is(err, errDesktopAutostartRejected) {
		status = fiber.StatusBadRequest
		code = "desktop_autostart_rejected"
	}
	return c.Status(status).JSON(fiber.Map{"error": err.Error(), "code": code})
}

// errDesktopAutostartRejected 讓桌面端把「暫存執行檔不能打開」這類使用者錯誤標成 400。
var errDesktopAutostartRejected = errors.New("desktop autostart rejected")

// DesktopAutostartRejected 包住拒絕打開的原因，HTTP 端回 400 並把原文給前端。
func DesktopAutostartRejected(err error) error {
	if err == nil {
		return nil
	}
	return rejectedAutostart{err: err}
}

type rejectedAutostart struct{ err error }

func (e rejectedAutostart) Error() string { return e.err.Error() }
func (e rejectedAutostart) Unwrap() error { return errDesktopAutostartRejected }
