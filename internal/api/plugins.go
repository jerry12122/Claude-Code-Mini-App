package api

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/plugins"
)

// PluginsHandler 是設定頁「外掛」的 API。只限擁有者，由路由掛的中介層把關。
type PluginsHandler struct{ db *db.DB }

func NewPluginsHandler(database *db.DB) *PluginsHandler { return &PluginsHandler{db: database} }

type pluginJSON struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Enabled     bool     `json:"enabled"`
	Runnable    bool     `json:"runnable"`
	Themes      int      `json:"themes"` // 這個外掛帶了幾個主題
	Unsupported []string `json:"unsupported"`
}

func (h *PluginsHandler) load() (string, []pluginJSON, error) {
	dir, err := plugins.Dir()
	if err != nil {
		return "", nil, err
	}
	list, err := plugins.List(dir)
	if err != nil {
		return "", nil, err
	}
	enabled, err := h.db.EnabledPlugins()
	if err != nil {
		return "", nil, err
	}
	out := make([]pluginJSON, 0, len(list))
	for _, p := range list {
		out = append(out, pluginJSON{Name: p.Name, Description: p.Description, Enabled: enabled[p.Name],
			Runnable: len(p.Hooks) > 0, Themes: len(p.Themes), Unsupported: append([]string{}, p.Unsupported...)})
	}
	return dir, out, nil
}

// List 處理 GET /settings/plugins。
func (h *PluginsHandler) List(c *fiber.Ctx) error {
	dir, list, err := h.load()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"dir": dir, "plugins": list})
}

// Themes 處理 GET /settings/themes。主題只有顏色與圓角、不會執行程式，所以不必先開啟外掛。
func (h *PluginsHandler) Themes(c *fiber.Ctx) error {
	dir, err := plugins.Dir()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	list, err := plugins.List(dir)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	themes := []plugins.Theme{}
	for _, p := range list {
		themes = append(themes, p.Themes...)
	}
	return c.JSON(fiber.Map{"themes": themes})
}

// Put 處理 PUT /settings/plugins/:name，內容 {"enabled":bool}；回傳更新後的整份清單。
func (h *PluginsHandler) Put(c *fiber.Ctx) error {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(c.Body(), &body); err != nil || body.Enabled == nil {
		return c.Status(400).JSON(fiber.Map{"error": "enabled 必須是 true 或 false"})
	}
	_, list, err := h.load()
	if err != nil {
		return c.Status(500).JSON(fiber.Map{"error": err.Error()})
	}
	name := c.Params("name")
	for _, p := range list {
		if p.Name != name {
			continue
		}
		if *body.Enabled && !p.Runnable {
			return c.Status(400).JSON(fiber.Map{"error": "這個外掛沒有 MINIAPP 可以執行的 hook"})
		}
		if err := h.db.SetPluginEnabled(p.Name, *body.Enabled); err != nil {
			return c.Status(500).JSON(fiber.Map{"error": err.Error()})
		}
		return h.List(c)
	}
	return c.Status(404).JSON(fiber.Map{"error": "找不到這個外掛"})
}
