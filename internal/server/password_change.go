package server

import (
	"mime"
	"net"
	"strings"
	"sync"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
)

type webPassword struct {
	// ponytail: 單 App 鎖序列化 bcrypt/磁碟提交與發 token；多實例需共享撤銷機制。
	mu       sync.Mutex
	hash     string
	sessions *auth.Store
	persist  func(string, string) error
}

func (p *webPassword) login(password string, issue func() error) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !config.CheckPassword(p.hash, password) {
		return false, nil
	}
	return true, issue()
}

// hasPassword 回答目前是否設有 web 密碼。
func (p *webPassword) hasPassword() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hash != ""
}

// check 只驗證密碼，不發登入（App 鎖定解鎖用）。
func (p *webPassword) check(password string) bool {
	p.mu.Lock()
	hash := p.hash
	p.mu.Unlock()
	return hash != "" && config.CheckPassword(hash, password)
}

func (p *webPassword) register(app *fiber.App, cfg *config.Config, nets []net.IPNet) {
	app.Post("/auth/password", api.JoinLimiter(), func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "no-store")
		if cfg.NoAuth {
			return c.SendStatus(403)
		}
		if !auth.IsAllowed(auth.RealIP(c), nets) {
			return c.SendStatus(403)
		}
		// 明確 Bearer + JSON；不採 cookie/query/TG/MCP/guest，也不放行跨來源表單。
		if origin := c.Get("Origin"); origin != "" && origin != c.Protocol()+"://"+c.Get("Host") {
			return c.SendStatus(403)
		}
		if site := c.Get("Sec-Fetch-Site"); site == "cross-site" {
			return c.SendStatus(403)
		}
		header := c.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			return c.SendStatus(401)
		}
		token := strings.TrimPrefix(header, "Bearer ")
		p.mu.Lock()
		defer p.mu.Unlock()
		if token == "" || token == cfg.McpToken {
			return c.SendStatus(401)
		}
		if valid, _ := p.sessions.Validate(token); !valid {
			return c.SendStatus(401)
		}
		mediaType, _, err := mime.ParseMediaType(c.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			return c.SendStatus(415)
		}
		if err := readJSONBody(c, 4096); err != nil {
			return err
		}
		var body struct {
			Current string `json:"current_password"`
			Next    string `json:"new_password"`
		}
		if c.BodyParser(&body) != nil {
			return c.Status(400).JSON(fiber.Map{"error": "請提供目前與新密碼"})
		}
		if len(body.Current) > 72 {
			return c.Status(400).JSON(fiber.Map{"error": "目前密碼不可超過 72 個 UTF-8 位元組"})
		}
		if !config.CheckPassword(p.hash, body.Current) {
			return c.Status(403).JSON(fiber.Map{"error": "目前密碼不正確", "code": "current_password_invalid"})
		}
		next, err := config.HashPassword(body.Next)
		if err != nil {
			return c.Status(400).JSON(fiber.Map{"error": err.Error()})
		}
		if p.persist(p.hash, next) != nil {
			return c.Status(409).JSON(fiber.Map{"error": "密碼未儲存；請檢查設定檔權限或並行修改後重試"})
		}
		p.hash = next
		p.sessions.DeleteAll()
		return c.JSON(fiber.Map{"ok": true})
	})
}
