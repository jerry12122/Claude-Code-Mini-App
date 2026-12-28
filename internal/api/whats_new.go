package api

import (
	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/version"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/whatsnew"
)

// WhatsNewHandler 是更新後版本重點彈窗的 API。只限擁有者，由路由掛的中介層把關。
type WhatsNewHandler struct {
	db      *db.DB
	running string
}

func NewWhatsNewHandler(database *db.DB) *WhatsNewHandler {
	return &WhatsNewHandler{db: database, running: version.Version}
}

// Get 回傳還沒看過的重點；沒有內容時三個清單皆空。
func (h *WhatsNewHandler) Get(c *fiber.Ctx) error {
	seen, err := h.db.WhatsNewSeen()
	if err != nil {
		return err
	}
	if seen == "" {
		has, err := h.db.HasSessions()
		if err != nil {
			return err
		}
		if !has { // 全新安裝：沒有「更新」可言
			if err := h.db.SetWhatsNewSeen(h.running); err != nil {
				return err
			}
			seen = h.running
		}
	}
	note := whatsnew.Since(seen, h.running)
	note.Version = h.running
	return c.JSON(note)
}

// Seen 記下目前版本已看過。
func (h *WhatsNewHandler) Seen(c *fiber.Ctx) error {
	if err := h.db.SetWhatsNewSeen(h.running); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
