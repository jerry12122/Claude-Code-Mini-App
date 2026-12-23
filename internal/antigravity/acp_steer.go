package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func onceACPSteerClosed(closeFn func()) func() {
	if closeFn == nil {
		return nil
	}
	var once sync.Once
	return func() { once.Do(closeFn) }
}

func ackACPSteer(req agent.SteerRequest, err error) {
	if req.Ack == nil {
		return
	}
	select {
	case req.Ack <- err:
	default:
	}
}

func drainPromptOutcomes[T any](done <-chan T, outstanding int) {
	for outstanding > 0 {
		<-done
		outstanding--
	}
}

// rejectSteer：這一輪沒有可寫的 ACP 連線。先關入口，再把後續插話 Ack 成失敗，讓上層改排隊。
func rejectSteer(opts agent.RunOptions, reason string) {
	if opts.OnSteerClosed != nil {
		opts.OnSteerClosed()
	}
	if opts.Steer == nil {
		return
	}
	go func() {
		for req := range opts.Steer {
			ackACPSteer(req, errors.New(reason))
		}
	}()
}

// startACPSteerRejector 在 initialize／session 準備期間把插話 Ack 成失敗，避免卡住連線。
func startACPSteerRejector(ctx context.Context, opts agent.RunOptions) func() {
	if opts.Steer == nil {
		return func() {}
	}
	pumpCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-pumpCtx.Done():
				return
			case req, ok := <-opts.Steer:
				if !ok {
					return
				}
				if req.IsWithdrawn() {
					ackACPSteer(req, errors.New("插話已撤回，改排隊"))
					continue
				}
				ackACPSteer(req, errors.New("回合尚未開始，插話改排隊"))
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

func (c *acpClient) promptTurn(ctx context.Context, sessionID string, opts agent.RunOptions, cb agent.EventCallback) (json.RawMessage, error) {
	type outcome struct {
		raw   json.RawMessage
		err   error
		steer bool
	}
	done := make(chan outcome, 4)
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	outstanding := 1
	startPrompt := func(text string, steer bool) {
		go func() {
			// 實際上限由下面的暫停計時決定；這裡給一個遠大於單輪的上限，避免 request 自己先 abort。
			raw, err := c.request(reqCtx, "session/prompt", map[string]any{
				"sessionId": sessionID,
				"prompt":    []any{map[string]any{"type": "text", "text": text}},
			}, 24*time.Hour)
			done <- outcome{raw: raw, err: err, steer: steer}
		}()
	}
	startPrompt(opts.Prompt, false)
	steer := opts.Steer
	closeSteer := func() {
		if opts.OnSteerClosed != nil {
			opts.OnSteerClosed()
			opts.OnSteerClosed = nil
		}
		steer = nil
	}
	defer closeSteer()
	remaining := promptTimeout()
	last := time.Now()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var lastOK json.RawMessage
	for {
		select {
		case o := <-done:
			outstanding--
			if o.err != nil {
				if o.steer {
					emitSteerMiss(cb, o.err)
				}
				if outstanding > 0 {
					// 還有其他 prompt 在跑：單一則失敗不結束原本回合。
					continue
				}
				if lastOK != nil {
					closeSteer()
					return lastOK, nil
				}
				closeSteer()
				return o.raw, o.err
			}
			lastOK = o.raw
			if outstanding > 0 {
				// agy 收到第二則 session/prompt 時會先結束前一則；回合以最後一則的回覆為準。
				continue
			}
			closeSteer()
			return o.raw, nil
		case req, ok := <-steer:
			if !ok {
				steer = nil
				continue
			}
			if req.IsWithdrawn() {
				ackACPSteer(req, errors.New("插話已撤回，改排隊"))
				continue
			}
			if strings.TrimSpace(req.Text) == "" {
				ackACPSteer(req, errors.New("插話是空的"))
				continue
			}
			if c.permWaiting.Load() {
				ackACPSteer(req, errors.New("等待授權時不能插話"))
				continue
			}
			if !req.MarkStarted() {
				ackACPSteer(req, errors.New("插話已撤回，改排隊"))
				continue
			}
			outstanding++
			startPrompt(req.Text, true)
			ackACPSteer(req, nil)
		case <-ctx.Done():
			// 先 abort 送 session/cancel，再等 request 收尾。若這裡直接 return，
			// runACP 的 close() 會搶在取消通知之前把傳輸關掉。
			cancel()
			c.abort(ctx.Err())
			drainPromptOutcomes(done, outstanding)
			return nil, ctx.Err()
		case <-tick.C:
			now := time.Now()
			if !c.permWaiting.Load() {
				remaining -= now.Sub(last)
			}
			last = now
			if remaining <= 0 {
				cancel()
				c.abort(context.DeadlineExceeded)
				drainPromptOutcomes(done, outstanding)
				return nil, context.DeadlineExceeded
			}
		}
	}
}

func emitSteerMiss(cb agent.EventCallback, err error) {
	if cb == nil || err == nil {
		return
	}
	cb(agent.Event{Type: agent.EventDelta, Text: "\n\n插話沒有送進去：" + err.Error()})
}
