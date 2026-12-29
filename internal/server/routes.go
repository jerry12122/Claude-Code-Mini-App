package server

import (
	"crypto/rand"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	fiberws "github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	mymcp "github.com/jerry12122/Claude-Code-Mini-App/internal/mcp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/static"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/sysmon"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// 以下是 runNormal 依序呼叫的組裝步驟，由原本單一函式按區塊搬出，路由註冊順序不變。

// openNormalDB 開 DB、恢復重啟前的狀態、背景同步模型清單並載入白名單。
func openNormalDB(cfg *config.Config, external isolatedExternal) (*db.DB, error) {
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
	return database, nil
}

// newNormalApp 建 Fiber app 並掛上全域中介層。
func newNormalApp(cfg *config.Config) *fiber.App {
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
	app.Use(closeStreamedBodyConn)
	app.Use(rejectCompressedBody)
	app.Use(securityHeaders)
	return app
}

// closeStreamedBodyConn：串流讀取的 body 不保證讀完，回應後一律關連線，避免殘留內容被當成下一個請求。
func closeStreamedBodyConn(c *fiber.Ctx) error {
	defer func() {
		if c.Context().RequestBodyStream() != nil {
			c.Context().SetConnectionClose()
		}
	}()
	return c.Next()
}

// 沒帶 Cache-Control 時 Chromium 會依 Last-Modified 啟發式快取，改了前端檔案後 F5 仍吃舊的（桌面版又沒有強制重載）。
// no-cache = 每次向 server 驗證，沒變動回 304，不是不快取。
// 全域注入防爬蟲與安全標頭，防止公網被搜尋引擎或自動化工具收錄與探測。
func securityHeaders(c *fiber.Ctx) error {
	c.Set("Cache-Control", "no-cache")
	c.Set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Referrer-Policy", "no-referrer")
	return c.Next()
}

// registerFrontend 掛 robots.txt、前端靜態資源、上傳圖片與設定精靈查詢。
func registerFrontend(app *fiber.App, assets fs.FS) {
	app.Get("/robots.txt", api.Robots)
	app.Use(staticCompress())
	app.Use(static.Handler(assets))
	// 聊天截圖（media.SaveBase64Image 寫入 internal/static/uploads）仍由磁碟提供，與嵌入的前端資源分開。
	app.Use("/uploads", static.UploadsHandler(static.Uploads))

	// 前端啟動時先問要不要進設定精靈。不需登入；cli-check 與 save 在正常模式不註冊，所以是 404。
	app.Get("/setup/status", api.SetupNotNeeded)
	app.Get("/desktop-files/:token", api.DesktopFile)
}

// registerSessionRoutes 掛會話、模型清單、分類與臨時分享的路由。
func registerSessionRoutes(app *fiber.App, authMiddleware fiber.Handler, database *db.DB, assets fs.FS) *api.SessionHandler {
	shareH := api.NewShareHandler(database, api.ShareHooks{Kick: ws.KickShare, Online: ws.ShareOnline}, assets)
	sh := api.NewSessionHandler(database)
	sh.OnSharesRevoked = shareH.KickAll
	schedH := api.NewSchedulesHandler(database)
	app.Get("/schedules", authMiddleware, settingsOwnerOnly, schedH.List)
	app.Post("/schedules", authMiddleware, settingsOwnerOnly, schedH.Create)
	app.Patch("/schedules/:id", authMiddleware, settingsOwnerOnly, schedH.Patch)
	app.Delete("/schedules/:id", authMiddleware, settingsOwnerOnly, schedH.Delete)
	app.Get("/sessions", authMiddleware, sh.List)
	app.Post("/sessions", authMiddleware, sh.Create)
	app.Post("/sessions/read-all", authMiddleware, sh.ReadAll)
	app.Patch("/sessions/:id", authMiddleware, sh.Patch)
	app.Delete("/sessions/:id", authMiddleware, sh.Delete)
	app.Get("/sessions/:id/messages", authMiddleware, sh.Messages)
	app.Get("/sessions/:id/tg-media/:msgId", authMiddleware, sh.TelegramMediaHTTP)
	app.Get("/model-options/:agentType", authMiddleware, sh.ModelOptions)
	app.Post("/model-options/refresh", authMiddleware, sh.RefreshModelOptions)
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
	return sh
}

// registerSettingsRoutes 掛外觀、一般設定、全域指示與 /config。
func registerSettingsRoutes(app *fiber.App, authMiddleware fiber.Handler, database *db.DB, cfg *config.Config, authH *api.AuthHandler, permReceiver *telegramReceiver) {
	sth := api.NewSettingsHandler(database, cfg.QuotaGuardPercent)
	limits := taskLimitsFromConfig(cfg)
	sth.SetTaskLimitConfig(limits.Global, limits.PerAgent)
	app.Get("/settings/appearance", authMiddleware, sth.GetAppearance)
	app.Put("/settings/appearance", authMiddleware, settingsOwnerOnly, sth.PutAppearance)
	sth.OnGeneralSaved = permReceiver.settingsChanged
	app.Get("/settings/telegram-buttons", authMiddleware, settingsOwnerOnly, permReceiver.getStatus)
	app.Get("/settings/general", authMiddleware, sth.GetGeneral)
	app.Put("/settings/general", authMiddleware, settingsOwnerOnly, sth.PutGeneral)
	app.Get("/settings/global-instruction", authMiddleware, sth.GetGlobalInstruction)
	app.Put("/settings/global-instruction", authMiddleware, settingsOwnerOnly, sth.PutGlobalInstruction)

	wnh := api.NewWhatsNewHandler(database)
	app.Get("/whats-new", authMiddleware, settingsOwnerOnly, wnh.Get)
	app.Post("/whats-new/seen", authMiddleware, settingsOwnerOnly, wnh.Seen)

	plh := api.NewPluginsHandler(database)
	app.Get("/settings/plugins", authMiddleware, settingsOwnerOnly, plh.List)
	app.Get("/settings/themes", authMiddleware, settingsOwnerOnly, plh.Themes)
	app.Put("/settings/plugins/:name", smallJSONBody, authMiddleware, settingsOwnerOnly, plh.Put)

	configDirs, _ := configAgentDirs(cfg) // 啟動時已驗證過
	ph := api.NewAgentProfileHandler(database, configDirs)
	app.Get("/agent-profiles", authMiddleware, ph.List)
	app.Put("/agent-config-dirs/:agent", authMiddleware, ph.SaveDefaultDir)
	app.Put("/agent-profiles/:agent/:name", authMiddleware, ph.Save)
	app.Delete("/agent-profiles/:agent/:name", authMiddleware, ph.Delete)

	app.Get("/config", authMiddleware, authH.Config)
}

// newVoiceHandler 由測試換成假的辨識服務。
var newVoiceHandler = api.NewVoiceHandler

// registerVoiceRoutes 掛語音輸入的設定與辨識。伺服器結束時要關閉回傳的 Dictator。
func registerVoiceRoutes(app *fiber.App, authMiddleware fiber.Handler, database *db.DB) *api.VoiceHandler {
	vh := newVoiceHandler(database)
	app.Get("/settings/voice", authMiddleware, settingsOwnerOnly, vh.GetSettings)
	app.Put("/settings/voice", smallJSONBody, authMiddleware, settingsOwnerOnly, vh.PutSettings)
	app.Get("/settings/voice/models", authMiddleware, settingsOwnerOnly, vh.Models)
	app.Post("/voice/prepare", authMiddleware, settingsOwnerOnly, vh.Prepare)
	app.Delete("/voice/prepare", authMiddleware, settingsOwnerOnly, vh.CancelPrepare)
	app.Post(voiceTranscribePath, authMiddleware, settingsOwnerOnly, vh.Transcribe)
	return vh
}

// registerWorkspaceRoutes 掛 git、開啟編輯器／資料夾與附件上傳。
func registerWorkspaceRoutes(app *fiber.App, authMiddleware fiber.Handler, database *db.DB) {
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
}

// registerQuotaRoutes 掛額度、系統狀態與檔案瀏覽。
func registerQuotaRoutes(app *fiber.App, authMiddleware fiber.Handler, database *db.DB, quotaSvc *quota.Service) {
	qh := api.NewQuotaHandler(quotaSvc)
	app.Get("/quota", authMiddleware, qh.GetAll)
	app.Get("/quota/:provider", authMiddleware, qh.Get)
	app.Post("/quota/:provider/refresh", authMiddleware, qh.Refresh)
	app.Get("/system/stats", authMiddleware, api.NewSystemHandler(sysmon.NewSampler()).Stats)
	filesH := api.NewFilesHandler(database)
	app.Get("/sessions/:id/files", authMiddleware, filesH.List)
	app.Get("/sessions/:id/files/content", authMiddleware, filesH.Content)
}

// requireWebSocketUpgrade 讓 WebSocket 路徑只接受升級請求，其餘回 426。
func requireWebSocketUpgrade(c *fiber.Ctx) error {
	if fiberws.IsWebSocketUpgrade(c) {
		return c.Next()
	}
	return fiber.ErrUpgradeRequired
}

// registerSockets 掛會話 WebSocket、事件推播、日誌串流與日誌等級。
func registerSockets(app *fiber.App, authMiddleware fiber.Handler, database *db.DB, cfg *config.Config, quotaSvc *quota.Service, rooms roomRuntime, external isolatedExternal, prefs *prefsRuntime, permReceiver *telegramReceiver) {
	app.Use("/sessions/:id/ws", requireWebSocketUpgrade)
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
	app.Use("/events", requireWebSocketUpgrade)
	app.Get("/events", authMiddleware, fiberws.New(guardedSocket(ws.NewEventsHandler())))
	app.Use("/logs/ws", requireWebSocketUpgrade)
	app.Get("/logs/ws", authMiddleware, fiberws.New(guardedSocket(ws.NewLogStreamHandler())))
	app.Get("/logs/level", authMiddleware, api.GetLogLevel)
	app.Put("/logs/level", authMiddleware, settingsOwnerOnly, prefs.putLogLevel)
	handlerOpts := []ws.HandlerOption{
		ws.WithNotifyConfig(prefs.notifyConfig),
		ws.WithQuotaGuardPercent(cfg.QuotaGuardPercent),
		ws.WithQuotaGuardSettings(func() (bool, float64) {
			gs, err := database.EffectiveGeneralSettings(cfg.QuotaGuardPercent)
			if err != nil {
				return false, 90
			}
			return gs.QuotaGuardEnabled, gs.QuotaGuardPercent
		}),
		ws.WithRoomBridge(rooms.bridge),
		ws.WithTelegramButtons(permReceiver.buttons),
	}
	if external.refresh != nil {
		handlerOpts = append(handlerOpts, ws.WithQuotaResumeRefresh(external.refresh))
	}
	app.Get("/sessions/:id/ws", noteSocketClient, rooms.wsAuth(authMiddleware), fiberws.New(guardedSocket(ws.NewHandler(database, cfg.BotToken, shellOpts, quotaSvc, notifyCfg, handlerOpts...))))
}

// registerMCP 掛公開 /mcp 與 Claude 權限橋接用的私有 /mcp/perm。
// /mcp 一律註冊，開關在 mcpRuntime：關著時回 404，與沒設定 token 時一樣；設定頁改了不必重啟。
func registerMCP(app *fiber.App, authMiddleware fiber.Handler, database *db.DB, cfg *config.Config, quotaSvc *quota.Service, mcpRT *mcpRuntime) {
	// MCP 連回自己的 WebSocket 用每次啟動隨機產生的內部 token，不用使用者的 token，撤銷 token 不會影響內部連線。
	header := http.Header{"Authorization": {"Bearer " + mcpRT.internalToken}}
	mcpRT.reg = mymcp.NewRegistry(func(sessionID string) string {
		return fmt.Sprintf("ws://127.0.0.1:%d/sessions/%s/ws", cfg.Server.Port, sessionID)
	}, header)
	mcpHandler := mymcp.NewHTTPHandlerWithHops(database, quotaSvc, mcpRT.reg, mcpRT.maxHops, cfg.BotToken, mcpRT.notifyUser)
	app.Post("/mcp", mcpRT.gate, authMiddleware, adaptor.HTTPHandler(mcpHandler))
	mcpRT.syncHandoff()
	if !mcpRT.enabled() {
		slog.Info("[mcp] MCP 服務關閉，可在設定頁開啟")
	}

	// Private CLI bridge: independent of public MCP and no_auth; only loopback + per-process secret.
	permToken := rand.Text()
	ws.SetClaudePermMCP(fmt.Sprintf("http://127.0.0.1:%d/mcp/perm", cfg.Server.Port), permToken)
	app.Post("/mcp/perm", claudePermAuth(permToken), adaptor.HTTPHandler(mymcp.NewPermHTTPHandler(ws.AskClaudePermission, ws.AskClaudeQuestion)))
}
