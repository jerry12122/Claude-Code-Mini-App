package server

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
)

// noteSocketClient 記下是哪台裝置連線（給連線／斷線紀錄用），並記錄被拒的連線：
// 前端連不回來時，光看「沒有新的連線」分不出是沒重試還是被擋。
func noteSocketClient(c *fiber.Ctx) error {
	// Fiber 的標頭字串在請求結束後會被重用，串接時就複製了一份。
	client := auth.RealIP(c) + " " + socketDevice(c.Get(fiber.HeaderUserAgent))
	c.Locals("ws_client", client)
	err := c.Next()
	status := c.Response().StatusCode()
	var fe *fiber.Error
	if errors.As(err, &fe) {
		status = fe.Code
	} else if err != nil {
		status = fiber.StatusInternalServerError
	}
	// 423（App 鎖定中）前端會一直重試到解鎖，不逐次記錄。
	if status >= 400 && status != fiber.StatusLocked {
		slog.Info("[ws] 連線被拒", "path", c.Path(), "status", status, "client", client)
	}
	return err
}

// socketDevice 取 User-Agent 第一個括號裡的裝置與系統；沒有括號就用原文。最多 60 個字。
func socketDevice(ua string) string {
	if _, rest, ok := strings.Cut(ua, "("); ok {
		ua, _, _ = strings.Cut(rest, ")")
	}
	if r := []rune(ua); len(r) > 60 {
		ua = string(r[:60])
	}
	return ua
}
