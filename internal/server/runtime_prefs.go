package server

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/logging"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// sessionTTLChoices 是設定頁「登入有效期」的選項（小時）；config 的值不在其中時前端另外列出。
var sessionTTLChoices = []int{24, 7 * 24, 30 * 24}

// prefsRuntime 讓通知、預設通知對象、登入有效期與 Debug 日誌在設定頁改了就生效。
// 設定頁沒改過的欄位沿用 config.yaml。
type prefsRuntime struct {
	db        *db.DB
	cfg       *config.Config
	configTTL time.Duration
	stores    []*auth.Store

	mu    sync.RWMutex
	prefs db.RuntimePrefs
}

func newPrefsRuntime(database *db.DB, cfg *config.Config, configTTL time.Duration, stores ...*auth.Store) (*prefsRuntime, error) {
	p := &prefsRuntime{db: database, cfg: cfg, configTTL: configTTL, stores: stores}
	prefs, err := database.GetRuntimePrefs()
	if err != nil {
		return nil, err
	}
	p.apply(prefs)
	return p, nil
}

// apply 換上新的覆寫值，並套用到登入有效期與日誌等級。
func (p *prefsRuntime) apply(prefs db.RuntimePrefs) {
	p.mu.Lock()
	p.prefs = prefs
	p.mu.Unlock()
	for _, s := range p.stores {
		s.SetTTL(p.sessionTTL())
	}
	if prefs.DebugLog != nil {
		logging.SetDebug(*prefs.DebugLog)
	}
}

func (p *prefsRuntime) snapshot() db.RuntimePrefs {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.prefs
}

// notifyConfig 是目前生效的 Telegram 任務通知設定。
func (p *prefsRuntime) notifyConfig() tg.NotifyConfig {
	if n := p.snapshot().Notify; n != nil {
		return tg.NotifyConfig{OnError: n.OnError, OnCancel: n.OnCancel, OnShellError: n.OnShellError,
			ErrorPreviewLen: n.ErrorPreviewLen, IncludePrompt: n.IncludePrompt, PromptPreviewLen: n.PromptPreviewLen}
	}
	c := p.cfg.Notify
	return tg.NotifyConfig{OnError: c.OnError, OnCancel: c.OnCancel, OnShellError: c.OnShellError,
		ErrorPreviewLen: c.ErrorPreviewLen, IncludePrompt: c.IncludePrompt, PromptPreviewLen: c.PromptPreviewLen}
}

// defaultNotifyTgID 是網頁登入時預設綁定的通知對象；0＝白名單只有一人時自動選。
func (p *prefsRuntime) defaultNotifyTgID() int64 {
	if id := p.snapshot().DefaultNotifyTgID; id != nil {
		return *id
	}
	return p.cfg.Web.DefaultNotifyTgID
}

func (p *prefsRuntime) sessionTTL() time.Duration {
	if h := p.snapshot().SessionTTLHours; h != nil {
		return time.Duration(*h) * time.Hour
	}
	return p.configTTL
}

func (p *prefsRuntime) register(app *fiber.App, authMiddleware fiber.Handler) {
	app.Get("/settings/runtime", authMiddleware, settingsOwnerOnly, p.get)
	app.Put("/settings/runtime", smallJSONBody, authMiddleware, settingsOwnerOnly, p.put)
}

type notifyJSON struct {
	OnError          bool `json:"onError"`
	OnCancel         bool `json:"onCancel"`
	OnShellError     bool `json:"onShellError"`
	ErrorPreviewLen  int  `json:"errorPreviewLen"`
	IncludePrompt    bool `json:"includePrompt"`
	PromptPreviewLen int  `json:"promptPreviewLen"`
}

func (p *prefsRuntime) get(c *fiber.Ctx) error {
	if c.Locals("share_id") != nil {
		return fiber.ErrForbidden
	}
	users, err := p.db.ListUsers()
	if err != nil {
		return fiber.ErrInternalServerError
	}
	if users == nil {
		users = []int64{}
	}
	n := p.notifyConfig()
	prefs := p.snapshot()
	return c.JSON(fiber.Map{
		"notify":             notifyJSON(n),
		"notifyFromConfig":   prefs.Notify == nil,
		"defaultNotifyTgId":  p.defaultNotifyTgID(),
		"users":              users,
		"botConfigured":      p.cfg.BotToken != "",
		"sessionTtlHours":    int(p.sessionTTL() / time.Hour),
		"sessionTtlChoices":  sessionTTLChoices,
		"sessionTtlFromConf": prefs.SessionTTLHours == nil,
		"debugLog":           logging.DebugEnabled(),
	})
}

// put 只改送來的欄位；其餘保持原樣（包含「還在沿用 config」的狀態）。
func (p *prefsRuntime) put(c *fiber.Ctx) error {
	if c.Locals("share_id") != nil {
		return fiber.ErrForbidden
	}
	var body struct {
		Notify            *notifyJSON `json:"notify"`
		DefaultNotifyTgID *int64      `json:"defaultNotifyTgId"`
		SessionTTLHours   *int        `json:"sessionTtlHours"`
	}
	if err := json.Unmarshal(c.Body(), &body); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "格式錯誤"})
	}
	next := p.snapshot()
	if body.Notify != nil {
		n := db.NotifyPrefs(*body.Notify)
		next.Notify = &n
	}
	if body.DefaultNotifyTgID != nil {
		if id := *body.DefaultNotifyTgID; id != 0 {
			ok, err := p.db.IsUserAllowed(id)
			if err != nil {
				return fiber.ErrInternalServerError
			}
			if !ok {
				return c.Status(400).JSON(fiber.Map{"error": "通知對象不在白名單內"})
			}
		}
		next.DefaultNotifyTgID = body.DefaultNotifyTgID
	}
	if body.SessionTTLHours != nil {
		next.SessionTTLHours = body.SessionTTLHours
	}
	if err := next.Validate(); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	if err := p.db.PutRuntimePrefs(next); err != nil {
		return fiber.ErrInternalServerError
	}
	p.apply(next)
	return p.get(c)
}

// putLogLevel 取代原本只在執行期生效的 PUT /logs/level：同時存進資料庫，重啟後保留。
func (p *prefsRuntime) putLogLevel(c *fiber.Ctx) error {
	var body struct {
		Debug *bool `json:"debug"`
	}
	if err := c.BodyParser(&body); err != nil || body.Debug == nil {
		return c.Status(400).JSON(fiber.Map{"error": "需要 debug 布林欄位"})
	}
	next := p.snapshot()
	next.DebugLog = body.Debug
	if err := p.db.PutRuntimePrefs(next); err != nil {
		return fiber.ErrInternalServerError
	}
	p.apply(next)
	slog.Info("[logs] Debug 日誌切換", "debug", *body.Debug)
	return c.JSON(fiber.Map{"debug": logging.DebugEnabled()})
}
