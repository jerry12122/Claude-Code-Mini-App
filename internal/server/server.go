// Package server 組裝 Fiber（靜態頁、REST、WebSocket、MCP）並聽 port。
// cmd/server 與 cmd/desktop 共用這份啟動流程。
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	fiberws "github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/antigravity"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/claude"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/codex"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/cursor"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/kiro"
	mymcp "github.com/jerry12122/Claude-Code-Mini-App/internal/mcp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/static"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/sysmon"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tgclient"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/version"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// Server 是已綁定 port 的 Fiber 服務。
// Shutdown 關掉監聽；之後 Wait 也會返回。
// 設定模式切到正常模式時會換掉 app／url，所以這些欄位都用 mu 保護。
type Server struct {
	mu         sync.Mutex
	app        *fiber.App
	url        string
	entryURL   string
	serveErr   error
	done       chan struct{}
	finishOnce sync.Once

	// 只在設定模式有值。切換時先關它，進行中的儲存連線仍可把回應送完。
	setupLn         net.Listener
	keepAlive       bool
	listenerStopped chan struct{}
}

// URL 是本機視窗要開的位址，例如 http://127.0.0.1:8080。
// 監聽仍是 :port（所有介面），瀏覽器與 Mini App 可以從區網連。
func (s *Server) URL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.url
}

// Wait 阻塞到 HTTP 服務結束。Shutdown 之後再呼叫也會立刻返回。
// 設定模式切換時不會因為舊監聽結束而返回，要等最終的正常模式伺服器結束。
func (s *Server) Wait() error {
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serveErr
}

// EntryURL 是要打開的網址。設定模式帶一次性憑證；正常模式與 URL 相同。
func (s *Server) EntryURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entryURL != "" {
		return s.entryURL
	}
	return s.url
}

// Shutdown 停止接受連線，並等 Listener 返回或 ctx 逾時。
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	var err error
	if app != nil {
		err = app.ShutdownWithContext(ctx)
	}
	select {
	case <-s.done:
	case <-ctx.Done():
	}
	return err
}

// finish 讓 Wait 返回。切換前後可能各有一條結束路徑，只准關一次。
func (s *Server) finish(err error) {
	s.finishOnce.Do(func() {
		s.mu.Lock()
		s.serveErr = err
		s.mu.Unlock()
		close(s.done)
	})
}

// Start 讀取工作目錄的 config.yaml、開啟 DB、綁定 port。
// 綁定成功才回傳；呼叫端需已呼叫 logging.Init。
func Start(ctx context.Context) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cfg, err := config.Load()
	if err != nil {
		if setupOnMissing(err) {
			return startSetup(ctx, 8080, setupOptions{})
		}
		return nil, err
	}
	return runNormal(ctx, cfg)
}

// startNormal 在設定檔已經寫好之後啟動正常模式。設定模式同埠切換會呼叫它；測試可注入替代品。
func startNormal(ctx context.Context) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	return runNormal(ctx, cfg)
}

type isolatedExternal struct {
	refresh      func(context.Context, string) (quota.Snapshot, error)
	seedProvider string
	seed         quota.Snapshot
}

// runNormal 是 Start 在 config.Load 成功之後的原流程。行為與抽出前相同，避免正常啟動讀兩次設定。
// ext 只有隔離臨時程序會帶入；正式 Start 不帶，模型同步與額度暖機維持原樣。
func runNormal(ctx context.Context, cfg *config.Config, ext ...isolatedExternal) (*Server, error) {
	var external isolatedExternal
	if len(ext) > 0 {
		external = ext[0]
	}
	allowedNets, err := auth.ParseCIDRs(cfg.Web.AllowedCIDRs)
	if err != nil {
		return nil, fmt.Errorf("CIDR 設定錯誤: %v", err)
	}
	if _, err := auth.ParseCIDRs(cfg.Web.TrustedProxies); err != nil {
		return nil, fmt.Errorf("web.trusted_proxies 設定錯誤: %v", err)
	}

	sessionTTL, err := time.ParseDuration(cfg.Web.SessionTTL)
	if err != nil {
		return nil, fmt.Errorf("web.session_ttl 格式錯誤 %q: %v", cfg.Web.SessionTTL, err)
	}
	sessions := auth.NewStore(sessionTTL)
	telegramSessions := auth.NewStore(sessionTTL)
	password := &webPassword{hash: cfg.Web.PasswordHash, sessions: sessions, persist: cfg.SavePasswordHash}

	database, err := db.Open(cfg.DB.Path)
	if err != nil {
		return nil, fmt.Errorf("DB 初始化失敗: %v", err)
	}

	if err := recoverSessionsAfterStartup(database, time.Now()); err != nil {
		database.Close()
		return nil, err
	}
	if err := database.ResetPendingMessages(); err != nil {
		database.Close()
		return nil, fmt.Errorf("重啟訊息狀態恢復失敗: %w", err)
	}
	if err := database.RecoverRoomJobs(); err != nil {
		database.Close()
		return nil, fmt.Errorf("工作室派工狀態恢復失敗: %w", err)
	}
	// 背景執行：各 CLI 抓清單各要 1 秒上下，而且失敗本來就不擋啟動。
	// 隔離啟動不跑這段，避免臨時程序去叫真 CLI。
	if external.refresh == nil {
		go syncModelOptions(database)
	}

	for _, id := range cfg.WhitelistTgIDs {
		if err := database.AddUser(id, ""); err != nil {
			slog.Info(fmt.Sprintf("新增白名單使用者 %d 失敗: %v", id, err))
		}
	}
	if len(cfg.WhitelistTgIDs) > 0 {
		slog.Info(fmt.Sprintf("白名單已載入，共 %d 位使用者", len(cfg.WhitelistTgIDs)))
	}

	app := fiber.New(fiber.Config{
		DisableStartupMessage:        false,
		EnableTrustedProxyCheck:      true,
		TrustedProxies:               cfg.Web.TrustedProxies,
		BodyLimit:                    smallBodyLimit,
		StreamRequestBody:            true,
		ReadTimeout:                  2 * time.Minute,
		DisablePreParseMultipartForm: true,
	})

	app.Server().HeaderReceived = requestLimits
	app.Use(func(c *fiber.Ctx) error {
		defer func() {
			if c.Context().RequestBodyStream() != nil {
				c.Context().SetConnectionClose()
			}
		}()
		return c.Next()
	})
	app.Use(rejectCompressedBody)

	// 沒帶 Cache-Control 時 Chromium 會依 Last-Modified 啟發式快取，改了前端檔案後 F5 仍吃舊的（桌面版又沒有強制重載）。
	// no-cache = 每次向 server 驗證，沒變動回 304，不是不快取。
	// 全域注入防爬蟲與安全標頭，防止公網被搜尋引擎或自動化工具收錄與探測。
	app.Use(func(c *fiber.Ctx) error {
		c.Set("Cache-Control", "no-cache")
		c.Set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet")
		c.Set("X-Content-Type-Options", "nosniff")
		c.Set("Referrer-Policy", "no-referrer")
		return c.Next()
	})

	// 爬蟲排除協議：全面禁止檢索
	app.Get("/robots.txt", func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, "text/plain; charset=utf-8")
		return c.SendString("User-agent: *\nDisallow: /\n")
	})
	// 首頁、JS、favicon 與分享頁都來自同一個前端資源來源（static.Assets）。
	assets := static.Assets
	app.Use(staticCompress())
	app.Use(static.Handler(assets))
	// 聊天截圖（media.SaveBase64Image 寫入 internal/static/uploads）仍由磁碟提供，與嵌入的前端資源分開。
	app.Use("/uploads", static.UploadsHandler(static.Uploads))

	// 前端啟動時先問要不要進設定精靈。不需登入；cli-check 與 save 在正常模式不註冊，所以是 404。
	app.Get("/setup/status", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"needs_setup": false})
	})

	app.Post("/auth/login", smallJSONBody, api.LoginFailureLimiter(), func(c *fiber.Ctx) error {
		if cfg.NoAuth {
			return c.Status(400).JSON(fiber.Map{"error": "no_auth 模式下不需登入"})
		}
		if cfg.Web.PasswordHash == "" {
			return c.Status(400).JSON(fiber.Map{"error": "伺服器未設定 web 密碼"})
		}

		ip := auth.RealIP(c)
		if !auth.IsAllowed(ip, allowedNets) {
			slog.Warn("[auth] 拒絕登入請求，非內網 IP", "ip", ip)
			return c.Status(403).JSON(fiber.Map{"error": "僅允許內網存取"})
		}

		var body struct {
			Password string `json:"password"`
			TgUserID int64  `json:"tg_user_id"`
		}
		if err := c.BodyParser(&body); err != nil || body.Password == "" {
			return c.Status(400).JSON(fiber.Map{"error": "請提供 password 欄位"})
		}
		if len(body.Password) > 72 {
			return c.Status(400).JSON(fiber.Map{"error": "密碼不可超過 72 個 UTF-8 位元組"})
		}
		valid, loginErr := password.login(body.Password, func() error {
			var bindTgID int64
			if body.TgUserID != 0 {
				allowed, err := database.IsUserAllowed(body.TgUserID)
				if err != nil {
					return c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
				}
				if !allowed {
					slog.Warn("[auth] Web 登入拒絕：不在白名單", "tg_user_id", body.TgUserID)
					return c.Status(403).JSON(fiber.Map{"error": "tg_user_id 不在白名單內"})
				}
				bindTgID = body.TgUserID
			} else {
				if cfg.Web.DefaultNotifyTgID != 0 {
					ok, err := database.IsUserAllowed(cfg.Web.DefaultNotifyTgID)
					if err != nil {
						return c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
					}
					if ok {
						bindTgID = cfg.Web.DefaultNotifyTgID
					} else {
						slog.Warn("[auth] default_notify_tg_id 不在白名單，略過", "tg_id", cfg.Web.DefaultNotifyTgID)
					}
				}
				if bindTgID == 0 {
					autoID, err := database.DefaultNotifyTgIDIfSingle()
					if err != nil {
						return c.Status(500).JSON(fiber.Map{"error": "DB 錯誤"})
					}
					bindTgID = autoID
				}
			}

			token, err := sessions.Create(bindTgID)
			if err != nil {
				return c.Status(500).JSON(fiber.Map{"error": "無法建立 session"})
			}
			slog.Info("[auth] Web 登入成功", "ip", ip)
			return c.JSON(fiber.Map{"ok": true, "token": token})
		})
		if !valid {
			slog.Warn("[auth] Web 密碼錯誤", "ip", ip)
			return c.Status(401).JSON(fiber.Map{"error": "密碼錯誤"})
		}
		return loginErr
	})
	password.register(app, cfg, allowedNets)

	app.Post("/auth/telegram", api.JoinLimiter(), smallJSONBody, func(c *fiber.Ctx) error {
		if cfg.NoAuth {
			return c.JSON(fiber.Map{"token": "tg_no_auth"})
		}
		user, err := tg.Verify(c.Get("X-Telegram-Init-Data"), cfg.BotToken)
		if err != nil {
			return c.Status(401).JSON(fiber.Map{"error": "登入已失效，請重新開啟 Mini App；草稿會保留", "code": "telegram_auth_expired"})
		}
		allowed, err := database.IsUserAllowed(user.ID)
		if err != nil {
			return fiber.ErrInternalServerError
		}
		if !allowed {
			return fiber.ErrForbidden
		}
		token, err := telegramSessions.Create(user.ID)
		if err != nil {
			return fiber.ErrInternalServerError
		}
		c.Set("Cache-Control", "no-store")
		return c.JSON(fiber.Map{"token": "tg_" + token})
	})

	app.Post("/auth/logout", func(c *fiber.Ctx) error {
		token := webSessionToken(c)
		if token != "" {
			sessions.Delete(token)
			telegramSessions.Delete(strings.TrimPrefix(token, "tg_"))
		}
		c.Cookie(&fiber.Cookie{
			Name:     "session_token",
			Value:    "",
			MaxAge:   -1,
			HTTPOnly: true,
			SameSite: "Strict",
		})
		return c.JSON(fiber.Map{"ok": true})
	})

	authMiddleware := func(c *fiber.Ctx) error {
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
		rawTGToken := webSessionToken(c)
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

		token := webSessionToken(c)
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

		return authorizedNext()
	}

	shareH := api.NewShareHandler(database, api.ShareHooks{Kick: ws.KickShare, Online: ws.ShareOnline}, assets)
	sh := api.NewSessionHandler(database)
	sh.OnSharesRevoked = shareH.KickAll
	app.Get("/sessions", authMiddleware, sh.List)
	app.Post("/sessions", authMiddleware, sh.Create)
	app.Post("/sessions/read-all", authMiddleware, sh.ReadAll)
	app.Patch("/sessions/:id", authMiddleware, sh.Patch)
	app.Delete("/sessions/:id", authMiddleware, sh.Delete)
	app.Get("/sessions/:id/messages", authMiddleware, sh.Messages)
	app.Get("/sessions/:id/tg-media/:msgId", authMiddleware, sh.TelegramMediaHTTP)
	app.Get("/model-options/:agentType", authMiddleware, sh.ModelOptions)
	// 不必重啟就重新抓各 CLI 的模型清單；會等到抓完才回（數秒），failed 為抓取失敗的 agent_type。
	app.Post("/model-options/refresh", authMiddleware, func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"failed": syncModelOptions(database)})
	})
	app.Get("/work-dirs", authMiddleware, sh.ListWorkDirs)
	ch := api.NewSessionCategoryHandler(database)
	app.Get("/session-categories", authMiddleware, ch.List)
	app.Post("/session-categories", authMiddleware, ch.Create)
	app.Patch("/session-categories/:id", authMiddleware, ch.Rename)
	app.Delete("/session-categories/:id", authMiddleware, ch.Delete)

	// 臨時共享聊天室：擁有者端走 authMiddleware；訪客加入頁與 join 不需驗證（join 靠 PIN＋限流＋鎖定）。
	app.Post("/sessions/:id/shares", authMiddleware, shareH.Create)
	app.Get("/sessions/:id/shares", authMiddleware, shareH.ListBySession)
	app.Get("/shares", authMiddleware, shareH.ListAll)
	app.Delete("/shares/ended", authMiddleware, shareH.ClearEnded)
	app.Delete("/shares/ended/:id", authMiddleware, shareH.ClearEnded)
	app.Delete("/shares/:id", authMiddleware, shareH.Revoke)
	app.Delete("/shares", authMiddleware, shareH.RevokeAll)
	app.Get("/guest/me", authMiddleware, shareH.Me)
	app.Get("/share/:token", shareH.Page)
	app.Post("/share/:token/join", api.JoinLimiter(), smallJSONBody, shareH.Join)

	sth := api.NewSettingsHandler(database, cfg.QuotaGuardPercent)
	app.Get("/settings/appearance", authMiddleware, sth.GetAppearance)
	app.Put("/settings/appearance", authMiddleware, sth.PutAppearance)
	app.Get("/settings/general", authMiddleware, sth.GetGeneral)
	app.Put("/settings/general", authMiddleware, sth.PutGeneral)
	app.Get("/settings/global-instruction", authMiddleware, sth.GetGlobalInstruction)
	app.Put("/settings/global-instruction", authMiddleware, sth.PutGlobalInstruction)

	app.Get("/config", authMiddleware, func(c *fiber.Ctx) error {
		web, _ := sessions.Validate(strings.TrimPrefix(c.Get("Authorization"), "Bearer "))
		return c.JSON(fiber.Map{"password_change": !cfg.NoAuth && strings.HasPrefix(c.Get("Authorization"), "Bearer ") && web, "shell_enabled": cfg.Shell.Enabled, "max_message_bytes": cfg.Server.MaxMessageBytes, "version": version.Version, "sha": version.Revision()})
	})

	oh := api.NewOpenHandler(database)
	gh := api.NewGitHandler(database)
	app.Get("/sessions/:id/git/status", authMiddleware, gh.Status)
	app.Get("/sessions/:id/git/branches", authMiddleware, gh.Branches)
	app.Post("/sessions/:id/git/checkout", authMiddleware, gh.Checkout)
	app.Post("/sessions/:id/git/pull", authMiddleware, gh.Pull)
	app.Post("/sessions/:id/git/push", authMiddleware, gh.Push)
	app.Post("/sessions/:id/open-vscode", authMiddleware, oh.OpenVSCode)
	app.Post("/sessions/:id/open-folder", authMiddleware, oh.OpenFolder)

	uh := api.NewUploadHandler(database)
	app.Post("/sessions/:id/uploads", authMiddleware, uh.Upload)
	app.Get("/sessions/:id/uploads/:attachmentId/details", authMiddleware, uh.Details)
	app.Get("/sessions/:id/uploads/:attachmentId", authMiddleware, uh.Content)

	quotaSvc := quota.NewService()
	if external.refresh == nil {
		go quotaSvc.Warmup(context.Background())
	} else {
		quotaSvc.UseFetch(external.refresh)
		if external.seedProvider != "" {
			quotaSvc.Store(external.seedProvider, external.seed)
		}
	}
	qh := api.NewQuotaHandler(quotaSvc)
	app.Get("/quota", authMiddleware, qh.GetAll)
	app.Get("/quota/:provider", authMiddleware, qh.Get)
	app.Post("/quota/:provider/refresh", authMiddleware, qh.Refresh)
	app.Get("/system/stats", authMiddleware, api.NewSystemHandler(sysmon.NewSampler()).Stats)
	filesH := api.NewFilesHandler(database)
	app.Get("/sessions/:id/files", authMiddleware, filesH.List)
	app.Get("/sessions/:id/files/content", authMiddleware, filesH.Content)
	roomRuntime := newRoomRuntime(database, cfg.Server.Port)
	if external.refresh != nil {
		roomRuntime.quotaRefresh = external.refresh
	} else {
		roomRuntime.quotaRefresh = quotaSvc.RefreshManual
	}
	roomRuntime.registerRoutes(app, authMiddleware, quotaSvc)

	tgMgr := tgclient.NewManager(cfg.TelegramClient, database)
	_ = tgMgr.Start(ctx)
	sh.TelegramHistory = tgMgr.HistoryPage
	sh.TelegramMedia = tgMgr.OpenMedia

	app.Use("/sessions/:id/ws", func(c *fiber.Ctx) error {
		if fiberws.IsWebSocketUpgrade(c) {
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})
	shellOpts := ws.ShellOpts{
		Enabled:         cfg.Shell.Enabled,
		Timeout:         cfg.Shell.Timeout,
		MaxOutputBytes:  cfg.Shell.MaxOutputBytes,
		AllowedCommands: cfg.Shell.AllowedCommands,
	}
	notifyCfg := tg.NotifyConfig{
		OnError:          cfg.Notify.OnError,
		OnCancel:         cfg.Notify.OnCancel,
		OnShellError:     cfg.Notify.OnShellError,
		ErrorPreviewLen:  cfg.Notify.ErrorPreviewLen,
		IncludePrompt:    cfg.Notify.IncludePrompt,
		PromptPreviewLen: cfg.Notify.PromptPreviewLen,
	}
	database.OnSessionChange = ws.NotifySessionsChanged
	app.Use("/events", func(c *fiber.Ctx) error {
		if fiberws.IsWebSocketUpgrade(c) {
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})
	app.Get("/events", authMiddleware, fiberws.New(guardedSocket(ws.NewEventsHandler())))
	app.Use("/logs/ws", func(c *fiber.Ctx) error {
		if fiberws.IsWebSocketUpgrade(c) {
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})
	app.Get("/logs/ws", authMiddleware, fiberws.New(guardedSocket(ws.NewLogStreamHandler())))
	app.Get("/logs/level", authMiddleware, api.GetLogLevel)
	app.Put("/logs/level", authMiddleware, api.PutLogLevel)
	handlerOpts := []ws.HandlerOption{
		ws.WithQuotaGuardPercent(cfg.QuotaGuardPercent),
		ws.WithQuotaGuardSettings(func() (bool, float64) {
			gs, err := database.EffectiveGeneralSettings(cfg.QuotaGuardPercent)
			if err != nil {
				return false, 90
			}
			return gs.QuotaGuardEnabled, gs.QuotaGuardPercent
		}),
		ws.WithRoomBridge(roomRuntime.bridge),
	}
	if external.refresh != nil {
		handlerOpts = append(handlerOpts, ws.WithQuotaResumeRefresh(external.refresh))
	}
	app.Get("/sessions/:id/ws", roomRuntime.wsAuth(authMiddleware), fiberws.New(guardedSocket(ws.NewHandler(database, cfg.BotToken, shellOpts, quotaSvc, notifyCfg, handlerOpts...))))

	if cfg.McpToken != "" {
		header := http.Header{"Authorization": {"Bearer " + cfg.McpToken}}
		reg := mymcp.NewRegistry(func(sessionID string) string {
			return fmt.Sprintf("ws://127.0.0.1:%d/sessions/%s/ws", cfg.Server.Port, sessionID)
		}, header)
		mcpHandler := mymcp.NewHTTPHandler(database, quotaSvc, reg, cfg.McpMaxHops, cfg.BotToken)
		app.Post("/mcp", authMiddleware, adaptor.HTTPHandler(mcpHandler))
		// agent session 失效時的自動交接要靠 MCP 讀舊會話，所以跟著 mcp_token 一起啟用。
		ws.SetHandoffStarter(reg.SendMessage)
	} else {
		slog.Info("[mcp] mcp_token 未設定，/mcp 停用")
	}

	// Private CLI bridge: independent of public MCP and no_auth; only loopback + per-process secret.
	permToken := rand.Text()
	ws.SetClaudePermMCP(fmt.Sprintf("http://127.0.0.1:%d/mcp/perm", cfg.Server.Port), permToken)
	app.Post("/mcp/perm", claudePermAuth(permToken), adaptor.HTTPHandler(mymcp.NewPermHTTPHandler(ws.AskClaudePermission, ws.AskClaudeQuestion)))

	if cfg.NoAuth {
		slog.Info("⚠️  no_auth: true，已跳過 Telegram 驗證（僅限開發環境）")
	}
	if cfg.BotToken == "" {
		slog.Info("[auth] bot_token 未設定，僅提供 web 密碼／訪客登入，Telegram 通知停用")
	}

	addr := serverListenAddress(cfg.Server.Port, external.refresh != nil)
	slog.Info(fmt.Sprintf("MiniApp v%s listening on %s", version.Version, addr))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("無法監聽 %s: %w", addr, err)
	}

	s := &Server{
		app:  app,
		url:  fmt.Sprintf("http://127.0.0.1:%d", cfg.Server.Port),
		done: make(chan struct{}),
	}
	go func() {
		err := roomRuntime.listen(ctx, app, ln)
		_ = database.Close()
		s.finish(err)
	}()
	return s, nil
}

// modelSyncMu 讓啟動時的背景同步與使用者手動重新抓取不會同時跑（兩邊都會啟動 CLI、寫同一張表）。
var modelSyncMu sync.Mutex

// syncModelOptions 抓各 agent 目前可用的模型清單並同步進 model_options 表（啟動時與手動重新抓取共用）。
// 任一 agent 取得失敗只記 log、不影響其他 agent，也不擋伺服器啟動；回傳失敗的 agent_type。
func syncModelOptions(database *db.DB) (failed []string) {
	modelSyncMu.Lock()
	defer modelSyncMu.Unlock()
	failed = []string{}
	apply := func(agentType string, live []db.ModelOption, err error) {
		if err != nil {
			slog.Info(fmt.Sprintf("[startup] 取得 %s model 清單失敗，略過: %v", agentType, err))
			failed = append(failed, agentType)
			return
		}
		if err := database.SyncModelOptions(agentType, live); err != nil {
			slog.Info(fmt.Sprintf("[startup] SyncModelOptions(%s) 失敗: %v", agentType, err))
			failed = append(failed, agentType)
		}
	}

	ctx := context.Background()

	claudeEntries, err := claude.FetchModelOptions(ctx)
	if err != nil {
		// 抓不到時不動 DB（同其他 agent），免得暫時性失敗（例如 PATH 找不到 claude）把已抓到的新模型洗掉；
		// 只有 DB 還沒有任何 Claude 選項（首次安裝）時，才用內建清單當種子。
		if existing, lerr := database.ListModelOptions(agent.TypeClaude); lerr == nil && len(existing) == 0 {
			slog.Info(fmt.Sprintf("[startup] 取得 claude model 清單失敗，改用內建清單當種子: %v", err))
			claudeEntries, err = claude.ModelOptions(), nil
		}
	}
	claudeOpts := make([]db.ModelOption, 0, len(claudeEntries))
	for _, e := range claudeEntries {
		claudeOpts = append(claudeOpts, db.ModelOption{ModelID: e.ModelID, Label: e.Label})
	}
	apply(agent.TypeClaude, claudeOpts, err)

	cursorEntries, err := cursor.FetchModelOptions(ctx)
	cursorOpts := make([]db.ModelOption, 0, len(cursorEntries))
	for _, e := range cursorEntries {
		cursorOpts = append(cursorOpts, db.ModelOption{ModelID: e.ModelID, Label: e.Label})
	}
	apply(agent.TypeCursor, cursorOpts, err)

	codexEntries, err := codex.FetchModelOptions()
	codexOpts := make([]db.ModelOption, 0, len(codexEntries))
	for _, e := range codexEntries {
		codexOpts = append(codexOpts, db.ModelOption{ModelID: e.ModelID, Label: e.Label})
	}
	apply(agent.TypeCodex, codexOpts, err)

	kiroEntries, err := kiro.FetchModelOptions(ctx)
	kiroOpts := make([]db.ModelOption, 0, len(kiroEntries))
	for _, e := range kiroEntries {
		kiroOpts = append(kiroOpts, db.ModelOption{ModelID: e.ModelID, Label: e.Label})
	}
	apply(agent.TypeKiro, kiroOpts, err)
	apply(agent.TypeKiroACP, kiroOpts, err)

	agyEntries, err := antigravity.FetchModelOptions(ctx)
	agyOpts := make([]db.ModelOption, 0, len(agyEntries))
	for _, e := range agyEntries {
		agyOpts = append(agyOpts, db.ModelOption{ModelID: e.ModelID, Label: e.Label})
	}
	apply(agent.TypeAntigravity, agyOpts, err)
	return failed
}

func webSessionToken(c *fiber.Ctx) string {
	if h := c.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	if t := c.Query("token"); t != "" {
		return t
	}
	return c.Cookies("session_token")
}

func serverListenAddress(port int, isolated bool) string {
	// 測試子程序明確啟用才限縮監聽；正式服務未設定時維持原本對外行為。
	if isolated || os.Getenv("MINIAPP_TEST_LOOPBACK") == "1" {
		return net.JoinHostPort("127.0.0.1", fmt.Sprint(port))
	}
	return fmt.Sprintf(":%d", port)
}

// The CLI bridge never accepts browser login, public MCP tokens, or proxy-supplied IPs.
func claudePermAuth(token string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if !c.Context().RemoteIP().IsLoopback() || subtle.ConstantTimeCompare([]byte(c.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			return fiber.ErrUnauthorized
		}
		return c.Next()
	}
}
