package server

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

const (
	// appLockGrace：Mini App 解鎖或操作後這段時間內關掉重開，不必再解鎖。
	appLockGrace = time.Minute
	// appLockMaxFailures 次密碼錯誤後，appLockBlock 內不接受解鎖。
	appLockMaxFailures = 5
	appLockBlock       = 15 * time.Minute
	// 標記在 Locals：這條路由自己處理鎖定（狀態、解鎖、上鎖），驗證中介層不擋。
	localAppLockExempt = "app_lock_exempt"
	localAppLockStore  = "app_lock_store"
	localAppLockToken  = "app_lock_token"
	localAppLockCh     = "app_lock_ch"
	// 長連線（WebSocket）定期檢查閒置用的函式。
	localAppLockIdleCheck  = "app_lock_idle_check"
	appLockSocketIdleCheck = 30 * time.Second
)

// appLock 是 App 鎖定：鎖住的登入對擁有者 API 一律回 423，解鎖用原本的 web 密碼。
// 鎖人不鎖工作：agent、佇列與通知都不受影響。MCP、訪客與 CLI bridge 不經過這裡。
type appLock struct {
	db       *db.DB
	cfg      *config.Config
	web      *auth.Store
	telegram *auth.Store
	password *webPassword
	now      func() time.Time
	// defaultNotifyTgID 是設定頁可改的預設通知對象；nil 時用 config。
	defaultNotifyTgID func() int64

	mu       sync.Mutex // 序列化設定快取與錯誤計數
	settings db.AppLockSettings
	loaded   bool
}

func newAppLock(database *db.DB, cfg *config.Config, web, telegram *auth.Store, password *webPassword) *appLock {
	return &appLock{db: database, cfg: cfg, web: web, telegram: telegram, password: password, now: time.Now}
}

// availability 回答這台能不能開鎖定；不能時附上原因。
func (l *appLock) availability() (bool, string) {
	if l.cfg.NoAuth {
		return false, "no_auth 模式沒有登入身分，無法使用鎖定"
	}
	if !l.password.hasPassword() {
		return false, "尚未設定 web 密碼；鎖定要用 web 密碼解鎖，請先設定密碼"
	}
	return true, ""
}

func (l *appLock) current() db.AppLockSettings {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.currentLocked()
}

func (l *appLock) currentLocked() db.AppLockSettings {
	if !l.loaded {
		s, err := l.db.GetAppLockSettings()
		if err != nil {
			slog.Warn("[applock] 讀取設定失敗，本次視為開啟", "err", err)
			return db.AppLockSettings{Enabled: true, IdleMinutes: db.DefaultAppLockIdleMinutes, LockOnHide: db.LockOnHideTelegram}
		}
		l.settings, l.loaded = s, true
	}
	return l.settings
}

// active：設定開啟且這台可用。
func (l *appLock) active() (db.AppLockSettings, bool) {
	s := l.current()
	ok, _ := l.availability()
	return s, s.Enabled && ok
}

// guard 在擁有者登入驗證通過後呼叫：記下鎖定用的資訊，鎖住（或閒置到期）時寫出 423。
// blocked 為 true 時回應已寫好，呼叫端不可再往下走。
func (l *appLock) guard(c *fiber.Ctx, store *auth.Store, token string) (blocked bool, err error) {
	state, ok := store.State(token)
	if !ok {
		return true, fiber.ErrUnauthorized
	}
	c.Locals(localAppLockStore, store)
	c.Locals(localAppLockToken, token)
	c.Locals(localAppLockCh, state.LockCh)
	c.Locals(localAppLockIdleCheck, func() {
		if s, on := l.active(); on {
			store.LockIfIdle(token, s.IdleDuration())
		}
	})
	if exempt, _ := c.Locals(localAppLockExempt).(bool); exempt {
		return false, nil
	}
	s, on := l.active()
	if !on {
		return false, nil
	}
	if store.LockIfIdle(token, s.IdleDuration()) {
		return true, lockedResponse(c)
	}
	return false, nil
}

// guardInitData：直接帶 initData 的請求沒有登入可鎖，開啟鎖定時一律擋下（前端只用它換登入）。
func (l *appLock) guardInitData(c *fiber.Ctx) (blocked bool, err error) {
	if exempt, _ := c.Locals(localAppLockExempt).(bool); exempt {
		return false, nil
	}
	if _, on := l.active(); on {
		return true, lockedResponse(c)
	}
	return false, nil
}

func lockedResponse(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	return c.Status(fiber.StatusLocked).JSON(fiber.Map{"error": "已鎖定，請輸入密碼解鎖", "code": "app_locked"})
}

// telegramStartsLocked：Mini App 換到的新登入，除非在寬限期內，一律從鎖住開始（否則關掉重開就繞過了）。
func (l *appLock) telegramStartsLocked(tgID int64) bool {
	if _, on := l.active(); !on {
		return false
	}
	return !l.telegram.RecentlyUnlocked(tgID, appLockGrace)
}

func appLockExempt(c *fiber.Ctx) error {
	c.Locals(localAppLockExempt, true)
	return c.Next()
}

// owner 取出這次請求的擁有者登入；MCP、訪客、no_auth 沒有可鎖的登入。
func owner(c *fiber.Ctx) (*auth.Store, string, bool) {
	store, _ := c.Locals(localAppLockStore).(*auth.Store)
	token, _ := c.Locals(localAppLockToken).(string)
	if store == nil || token == "" || c.Locals("mcp_agent") == true {
		return nil, "", false
	}
	return store, token, true
}

// requireBearer：會改狀態的鎖定 API 只收明確的 Bearer（不收 cookie／query），避免跨站表單觸發。
func requireBearer(c *fiber.Ctx) error {
	if !strings.HasPrefix(c.Get("Authorization"), "Bearer ") {
		return fiber.ErrUnauthorized
	}
	if c.Get("Sec-Fetch-Site") == "cross-site" {
		return fiber.ErrForbidden
	}
	return nil
}

func (l *appLock) register(app *fiber.App, authMiddleware, loginLimit fiber.Handler) {
	app.Get("/auth/lock-status", appLockExempt, authMiddleware, l.status)
	app.Post("/auth/lock", appLockExempt, authMiddleware, l.lock)
	app.Post("/auth/lock-all", appLockExempt, authMiddleware, l.lockAll)
	app.Post("/auth/activity", appLockExempt, authMiddleware, l.activity)
	app.Post("/auth/unlock", smallJSONBody, loginLimit, appLockExempt, authMiddleware, l.unlock)
	app.Get("/settings/app-lock", authMiddleware, l.getSettings)
	app.Put("/settings/app-lock", smallJSONBody, loginLimit, authMiddleware, l.putSettings)
}

func (l *appLock) statusBody(store *auth.Store, token string) fiber.Map {
	s, on := l.active()
	available, reason := l.availability()
	state, _ := store.State(token)
	body := fiber.Map{
		"enabled":     on,
		"available":   available,
		"locked":      on && state.Locked,
		"idleMinutes": s.IdleMinutes,
		"lockOnHide":  s.LockOnHide,
	}
	if reason != "" {
		body["reason"] = reason
	}
	if f, err := l.db.GetAppLockFailures(); err == nil && f.BlockedUntil.After(l.now()) {
		body["blockedUntil"] = f.BlockedUntil.UTC().Format(time.RFC3339)
	}
	return body
}

func (l *appLock) status(c *fiber.Ctx) error {
	store, token, ok := owner(c)
	if !ok {
		return c.JSON(fiber.Map{"enabled": false, "available": false, "locked": false})
	}
	c.Set("Cache-Control", "no-store")
	// 閒置到期也要在這裡反映出來（前端靠它判斷要不要蓋上鎖定畫面）。
	if s, on := l.active(); on {
		store.LockIfIdle(token, s.IdleDuration())
	}
	return c.JSON(l.statusBody(store, token))
}

func (l *appLock) lock(c *fiber.Ctx) error {
	store, token, ok := owner(c)
	if !ok {
		return fiber.ErrForbidden
	}
	if err := requireBearer(c); err != nil {
		return err
	}
	if _, on := l.active(); on {
		store.Lock(token)
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (l *appLock) lockAll(c *fiber.Ctx) error {
	if _, _, ok := owner(c); !ok {
		return fiber.ErrForbidden
	}
	if err := requireBearer(c); err != nil {
		return err
	}
	if _, on := l.active(); !on {
		return c.Status(409).JSON(fiber.Map{"error": "鎖定尚未開啟", "code": "app_lock_disabled"})
	}
	l.web.LockAll()
	l.telegram.LockAll()
	slog.Info("[applock] 已鎖定所有裝置", "ip", auth.RealIP(c))
	return c.JSON(fiber.Map{"ok": true})
}

func (l *appLock) activity(c *fiber.Ctx) error {
	store, token, ok := owner(c)
	if !ok {
		return c.SendStatus(fiber.StatusNoContent)
	}
	if s, on := l.active(); on && store.LockIfIdle(token, s.IdleDuration()) {
		return lockedResponse(c)
	}
	store.Touch(token)
	return c.SendStatus(fiber.StatusNoContent)
}

// checkPassword 驗 web 密碼並維護連續錯誤計數。回傳 nil 表示通過；否則已寫出回應。
func (l *appLock) checkPassword(c *fiber.Ctx, store *auth.Store, token, password string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := l.db.GetAppLockFailures()
	if err != nil {
		return false, fiber.ErrInternalServerError
	}
	now := l.now()
	if f.BlockedUntil.After(now) {
		c.Set("Retry-After", fmt.Sprint(int(f.BlockedUntil.Sub(now).Seconds())+1))
		return false, c.Status(429).JSON(fiber.Map{
			"error":        "密碼錯誤次數過多，請稍後再試",
			"code":         "app_lock_blocked",
			"blockedUntil": f.BlockedUntil.UTC().Format(time.RFC3339),
		})
	}
	if l.password.check(password) {
		if f.Count != 0 || !f.BlockedUntil.IsZero() {
			_ = l.db.PutAppLockFailures(db.AppLockFailures{})
		}
		return true, nil
	}
	c.Locals(api.LocalPasswordFailed, true) // 解鎖錯誤回 403（避免前端當成登出），仍要算進登入限流
	f.Count++
	state, _ := store.State(token)
	if f.Count >= appLockMaxFailures {
		f = db.AppLockFailures{BlockedUntil: now.Add(appLockBlock)}
		if err := l.db.PutAppLockFailures(f); err != nil {
			return false, fiber.ErrInternalServerError
		}
		entry := "Telegram Mini App"
		if store == l.web {
			entry = "網頁或桌面版"
			// 網頁登入直接撤銷，要重新用密碼登入。Telegram 重開也會從鎖住開始，不必撤銷。
			store.Delete(token)
		}
		slog.Warn("[applock] 解鎖密碼連續錯誤，暫停解鎖", "ip", auth.RealIP(c), "entry", entry)
		l.notify(state.TgID, fmt.Sprintf("⚠️ 有人在%s連續輸錯解鎖密碼 %d 次，%d 分鐘內暫停解鎖。", entry, appLockMaxFailures, int(appLockBlock.Minutes())))
		return false, c.Status(429).JSON(fiber.Map{
			"error":        fmt.Sprintf("密碼錯誤次數過多，%d 分鐘後再試", int(appLockBlock.Minutes())),
			"code":         "app_lock_blocked",
			"blockedUntil": f.BlockedUntil.UTC().Format(time.RFC3339),
		})
	}
	if err := l.db.PutAppLockFailures(f); err != nil {
		return false, fiber.ErrInternalServerError
	}
	return false, c.Status(403).JSON(fiber.Map{
		"error":     "密碼錯誤",
		"code":      "app_lock_wrong_password",
		"remaining": appLockMaxFailures - f.Count,
	})
}

func (l *appLock) notify(tgID int64, text string) {
	chatID := tgID
	if chatID == 0 && l.defaultNotifyTgID != nil {
		chatID = l.defaultNotifyTgID()
	} else if chatID == 0 {
		chatID = l.cfg.Web.DefaultNotifyTgID
	}
	if chatID == 0 || l.cfg.BotToken == "" {
		return
	}
	go func() {
		if err := tg.Notify(l.cfg.BotToken, chatID, text); err != nil {
			slog.Warn("[applock] 通知送出失敗", "err", err)
		}
	}()
}

func readPasswordBody(c *fiber.Ctx, dst any) error {
	if err := c.BodyParser(dst); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": "格式錯誤"})
	}
	return nil
}

func (l *appLock) unlock(c *fiber.Ctx) error {
	store, token, ok := owner(c)
	if !ok {
		return fiber.ErrForbidden
	}
	if err := requireBearer(c); err != nil {
		return err
	}
	c.Set("Cache-Control", "no-store")
	var body struct {
		Password string `json:"password"`
	}
	if err := readPasswordBody(c, &body); err != nil {
		return err
	}
	if body.Password == "" {
		return c.Status(400).JSON(fiber.Map{"error": "請輸入密碼"})
	}
	if len(body.Password) > 72 {
		return c.Status(400).JSON(fiber.Map{"error": "密碼不可超過 72 個 UTF-8 位元組"})
	}
	passed, err := l.checkPassword(c, store, token, body.Password)
	if !passed {
		return err
	}
	store.Unlock(token)
	return c.JSON(fiber.Map{"ok": true})
}

func (l *appLock) getSettings(c *fiber.Ctx) error {
	if _, _, ok := owner(c); !ok {
		return fiber.ErrForbidden
	}
	s := l.current()
	available, reason := l.availability()
	body := fiber.Map{"enabled": s.Enabled && available, "idleMinutes": s.IdleMinutes, "lockOnHide": s.LockOnHide, "available": available}
	if reason != "" {
		body["reason"] = reason
	}
	return c.JSON(body)
}

// putSettings 改鎖定設定一律要附 web 密碼：避免趁沒鎖時被人直接關掉。
func (l *appLock) putSettings(c *fiber.Ctx) error {
	store, token, ok := owner(c)
	if !ok {
		return fiber.ErrForbidden
	}
	if err := requireBearer(c); err != nil {
		return err
	}
	var body struct {
		db.AppLockSettings
		Password string `json:"password"`
	}
	if err := readPasswordBody(c, &body); err != nil {
		return err
	}
	next := body.AppLockSettings
	if err := next.Validate(); err != nil {
		return c.Status(400).JSON(fiber.Map{"error": err.Error()})
	}
	if available, reason := l.availability(); next.Enabled && !available {
		return c.Status(400).JSON(fiber.Map{"error": reason, "code": "app_lock_unavailable"})
	}
	if body.Password == "" || len(body.Password) > 72 {
		return c.Status(400).JSON(fiber.Map{"error": "請輸入目前的 web 密碼", "code": "password_required"})
	}
	passed, err := l.checkPassword(c, store, token, body.Password)
	if !passed {
		return err
	}
	l.mu.Lock()
	prev := l.currentLocked()
	saved, err := l.db.PutAppLockSettings(next)
	if err == nil {
		l.settings, l.loaded = saved, true
	}
	l.mu.Unlock()
	if err != nil {
		if errors.Is(err, db.ErrAppLockIdle) || errors.Is(err, db.ErrAppLockHide) {
			return c.Status(400).JSON(fiber.Map{"error": err.Error()})
		}
		return fiber.ErrInternalServerError
	}
	if !prev.Enabled && saved.Enabled {
		// 剛打開時，既有登入的閒置時間從現在起算，不然很久沒回報操作的裝置會立刻被鎖。
		l.web.ResetIdle()
		l.telegram.ResetIdle()
	}
	slog.Info("[applock] 鎖定設定已更新", "enabled", saved.Enabled, "idle_minutes", saved.IdleMinutes, "lock_on_hide", saved.LockOnHide)
	return c.JSON(fiber.Map{"enabled": saved.Enabled, "idleMinutes": saved.IdleMinutes, "lockOnHide": saved.LockOnHide, "available": true})
}
