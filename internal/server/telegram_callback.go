package server

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// 接收狀態，設定頁照這個值顯示。
const (
	tgReceiverOff      = "off"
	tgReceiverStarting = "starting"
	tgReceiverOK       = "ok"
	tgReceiverConflict = "conflict"
	tgReceiverError    = "error"
)

const telegramPollWait = 50 * time.Second

// 重試間隔；測試可縮短。
var (
	telegramConflictRetry = 60 * time.Second
	telegramErrorRetry    = 15 * time.Second
)

// telegramReceiver 以 long polling 接收授權按鈕的點擊。設定關閉或沒有 bot token 時不連線。
type telegramReceiver struct {
	db    *db.DB
	token string
	lock  *appLock

	mu     sync.Mutex
	state  string
	cancel context.CancelFunc // 中止目前這次等待
}

func newTelegramReceiver(database *db.DB, token string, lock *appLock) *telegramReceiver {
	return &telegramReceiver{db: database, token: token, lock: lock, state: tgReceiverOff}
}

func (r *telegramReceiver) enabled() bool {
	if r.token == "" {
		return false
	}
	gs, err := r.db.GetGeneralSettings()
	return err == nil && gs.TelegramPermissionButtons
}

// allowAllowed：啟用 App 鎖定時，Telegram 上不能允許，否則拿到手機的人可以繞過鎖定。
func (r *telegramReceiver) allowAllowed() bool {
	_, locked := r.lock.active()
	return !locked
}

// buttons 給 ws 層決定通知要不要附按鈕。收不到點擊時（衝突）附了也沒用，改送原本的通知。
func (r *telegramReceiver) buttons() (on, allow bool) {
	return r.enabled() && r.status() != tgReceiverConflict, r.allowAllowed()
}

func (r *telegramReceiver) status() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

func (r *telegramReceiver) setState(state string, err error) {
	r.mu.Lock()
	changed := r.state != state
	r.state = state
	r.mu.Unlock()
	if !changed {
		return
	}
	if err != nil {
		slog.Warn("[tg] 授權按鈕接收狀態改變", "state", state, "err", err)
	} else {
		slog.Info("[tg] 授權按鈕接收狀態改變", "state", state)
	}
}

// settingsChanged 中止目前的等待，讓迴圈重新讀設定。
func (r *telegramReceiver) settingsChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		r.cancel()
	}
}

// step 回傳可被 settingsChanged 中止的 ctx。必須在讀設定之前取得，設定改變才不會漏掉。
func (r *telegramReceiver) step(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()
	return ctx, cancel
}

// start 在背景接收；回傳的 stop 會等迴圈結束。
func (r *telegramReceiver) start(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); r.run(ctx) }()
	return func() { cancel(); <-done }
}

func (r *telegramReceiver) run(ctx context.Context) {
	if r.token == "" {
		return
	}
	var offset int64
	for ctx.Err() == nil {
		stepCtx, cancel := r.step(ctx)
		if !r.enabled() {
			r.setState(tgReceiverOff, nil)
			<-stepCtx.Done()
			cancel()
			continue
		}
		wait := telegramPollWait
		if s := r.status(); s != tgReceiverOK {
			wait = 0 // 先快問一次，設定頁不用等整段 long polling 才知道結果
			if s == tgReceiverOff {
				r.setState(tgReceiverStarting, nil)
			}
		}
		callbacks, next, err := tg.PollCallbacks(stepCtx, r.token, offset, wait)
		offset = next
		switch {
		case stepCtx.Err() != nil:
		case errors.Is(err, tg.ErrConflict): // 不刪對方的 webhook
			r.setState(tgReceiverConflict, err)
			sleepCtx(stepCtx, telegramConflictRetry)
		case err != nil:
			r.setState(tgReceiverError, err)
			sleepCtx(stepCtx, telegramErrorRetry)
		default:
			r.setState(tgReceiverOK, nil)
		}
		cancel()
		for _, c := range callbacks {
			text := ws.AnswerTelegramPermission(r.db, c.UserID, c.Data, r.allowAllowed())
			go func() {
				if err := tg.AnswerCallback(ctx, r.token, c.ID, text); err != nil {
					slog.Info("[tg] 回覆按鈕提示失敗", "err", err)
				}
			}()
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// getStatus GET /settings/telegram-buttons
func (r *telegramReceiver) getStatus(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"available": r.token != "", "state": r.status(), "app_lock": !r.allowAllowed()})
}
