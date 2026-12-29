// Package server 組裝 Fiber（靜態頁、REST、WebSocket、MCP）並聽 port。
// cmd/server 與 cmd/desktop 共用這份啟動流程。
package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"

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
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/static"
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

// Shutdown 停止接受連線、停掉所有進行中的 agent 與終端機任務（連同子程序），
// 並等 Listener 返回或 ctx 逾時。
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	var err error
	if app != nil {
		err = app.ShutdownWithContext(ctx)
	}
	if stopErr := ws.StopAllWork(ctx); stopErr != nil {
		err = errors.Join(err, stopErr)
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

	configAccounts, err := configAccountDefs(cfg)
	if err != nil {
		return nil, err
	}
	configDirs, err := configAgentDirs(cfg)
	if err != nil {
		return nil, err
	}
	database, err := openNormalDB(cfg, external)
	if err != nil {
		return nil, err
	}
	ws.SetAccountSource(accountSource(configAccounts, database))
	if err := api.ApplyAgentConfigDirs(database, configDirs); err != nil {
		database.Close()
		return nil, fmt.Errorf("套用 agent 設定目錄失敗: %w", err)
	}
	prefs, err := newPrefsRuntime(database, cfg, sessionTTL, sessions, telegramSessions)
	if err != nil {
		database.Close()
		return nil, fmt.Errorf("讀取設定失敗: %w", err)
	}

	app := newNormalApp(cfg)
	// 首頁、JS、favicon 與分享頁都來自同一個前端資源來源（static.Assets）。
	assets := static.Assets
	registerFrontend(app, assets)

	authH := api.NewAuthHandler(cfg, database, sessions, telegramSessions, allowedNets, password.login)
	authH.DefaultNotifyTgID = prefs.defaultNotifyTgID
	lock := newAppLock(database, cfg, sessions, telegramSessions, password)
	lock.defaultNotifyTgID = prefs.defaultNotifyTgID
	authH.TelegramStartsLocked = lock.telegramStartsLocked
	// 登入與解鎖共用同一份錯誤計數，不能換個入口重新猜。
	passwordLimit := api.LoginFailureLimiter()
	app.Post("/auth/login", smallJSONBody, passwordLimit, authH.Login)
	password.register(app, cfg, allowedNets)
	app.Post("/auth/telegram", api.JoinLimiter(), smallJSONBody, authH.Telegram)
	app.Post("/auth/logout", authH.Logout)

	mcpRT, err := newMCPRuntime(database, cfg)
	if err != nil {
		database.Close()
		return nil, fmt.Errorf("讀取 MCP 設定失敗: %w", err)
	}
	mcpRT.notifyUser = prefs.defaultNotifyTgID
	authMiddleware := newAuthMiddleware(cfg, database, sessions, telegramSessions, allowedNets, sessionTTL, lock, mcpRT)
	lock.register(app, authMiddleware, passwordLimit)
	sh := registerSessionRoutes(app, authMiddleware, database, assets)
	sh.SyncModelOptions = func() []string { return syncModelOptions(database) }
	permReceiver := newTelegramReceiver(database, cfg.BotToken, lock)
	registerSettingsRoutes(app, authMiddleware, database, cfg, authH, permReceiver)
	prefs.register(app, authMiddleware)
	voiceH := registerVoiceRoutes(app, authMiddleware, database)
	registerServerSettings(app, authMiddleware, cfg)
	registerDesktopUpdateRoutes(app, authMiddleware)
	registerDesktopAutostartRoutes(app, authMiddleware)
	registerWorkspaceRoutes(app, authMiddleware, database)

	quotaSvc := quota.NewService()
	quotaSvc.SetAccountResolver(ws.QuotaAccountResolver)
	if external.refresh == nil {
		go quotaSvc.Warmup(context.Background())
	} else {
		quotaSvc.UseFetch(external.refresh)
		if external.seedProvider != "" {
			quotaSvc.Store(external.seedProvider, external.seed)
		}
	}
	registerQuotaRoutes(app, authMiddleware, database, quotaSvc)
	roomRuntime := newRoomRuntime(database, cfg.Server.Port)
	if external.refresh != nil {
		roomRuntime.quotaRefresh = external.refresh
	} else {
		roomRuntime.quotaRefresh = quotaSvc.RefreshManual
	}
	applyStoredTaskLimits(database, cfg)
	ws.SetTaskKick(roomRuntime.kickTasks)
	roomRuntime.registerRoutes(app, authMiddleware, quotaSvc)

	tgMgr := tgclient.NewManager(cfg.TelegramClient, database)
	// tgclient 不 import ws：同步狀態與推播出口都由這裡注入。
	ws.SetTelegramSyncState(tgMgr.SessionSyncState)
	ws.SetTelegramScopeResolver(tgMgr.SyncScope)
	tgclient.SetPublisher(tgclient.Publisher{
		Message:         ws.BroadcastTelegramMessage,
		Delivery:        ws.BroadcastTelegramDelivery,
		Sync:            ws.BroadcastTelegramSync,
		SessionMessage:  ws.BroadcastSessionMessage,
		SessionsChanged: ws.NotifySessionsChanged,
	})
	_ = tgMgr.Start(ctx)
	sh.TelegramHistory = tgMgr.HistoryPage
	sh.TelegramMedia = tgMgr.OpenMedia

	registerSockets(app, authMiddleware, database, cfg, quotaSvc, roomRuntime, external, prefs, permReceiver)
	registerMCP(app, authMiddleware, database, cfg, quotaSvc, mcpRT)
	registerMCPSettings(app, authMiddleware, passwordLimit, cfg, lock, mcpRT)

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
	stopPolling := permReceiver.start(ctx)
	go func() {
		err := roomRuntime.listen(ctx, app, ln)
		stopPolling()
		voiceH.Dictator.Shutdown()
		stopWorkThenClose(database)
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

// stopWorkThenClose：監聽一關就會走到這裡，進行中的回合還沒停；先停完、把結果寫回去，才能關資料庫。
func stopWorkThenClose(database io.Closer) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ws.StopAllWork(ctx); err != nil {
		slog.Error("關閉資料庫前仍有工作未收尾", "err", err)
	}
	_ = database.Close()
}
