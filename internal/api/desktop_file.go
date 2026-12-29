package api

import (
	"mime"
	"path/filepath"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/folderpick"
)

// DesktopFile GET /desktop-files/:token：把使用者剛在桌面選檔視窗選的檔案交給頁面。
// 代碼隨機、只能用一次，且只由本機視窗產生，所以不另外要求登入標頭。
func DesktopFile(c *fiber.Ctx) error {
	f, err := folderpick.OpenShared(c.Params("token"))
	if err != nil {
		return jsonErr(c, 404, "檔案不存在或已取走")
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		return jsonErr(c, 404, "檔案無法讀取")
	}
	kind := mime.TypeByExtension(filepath.Ext(f.Name()))
	if kind == "" {
		kind = "application/octet-stream"
	}
	c.Set("Cache-Control", "no-store")
	c.Set("Content-Type", kind)
	c.Set("Content-Disposition", "attachment")
	return c.SendStream(f, int(st.Size())) // SendStream 讀完會關檔
}
