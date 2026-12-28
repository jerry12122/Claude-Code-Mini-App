package antigravity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/stt"
)

// dictationIdle 是預備好的程序沒人用時保留多久，比單次錄音上限長一點。
const dictationIdle = 4 * time.Minute

// Dictator 用伺服器上已登入的 agy 聽寫。每次錄音各用一個程序與對話。
type Dictator struct {
	idle time.Duration
	ctx  context.Context
	stop context.CancelFunc

	mu      sync.Mutex
	stopped bool
	ready   *preparation   // 最多一個；誰把它拿走，誰負責 release
	running sync.WaitGroup // 還沒 release 完的 preparation
}

// preparation 是一個正在啟動或已可使用的程序。done 關閉後才能讀 run。
type preparation struct {
	model  string
	cancel context.CancelFunc // 中止啟動
	expire *time.Timer
	done   chan struct{}
	run    *dictation // 啟動失敗時為 nil
	err    error
}

func NewDictator() *Dictator {
	d := &Dictator{idle: dictationIdle}
	d.ctx, d.stop = context.WithCancel(context.Background())
	return d
}

// start 在背景啟動程序；已關閉時回 nil。回傳的 preparation 一定要 release。
func (d *Dictator) start(model string) *preparation {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return nil
	}
	d.running.Add(1)
	ctx, cancel := context.WithCancel(d.ctx)
	p := &preparation{model: model, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		p.run, p.err = startDictation(ctx, model)
	}()
	return p
}

// release 在背景結束程序並清掉紀錄，不讓呼叫端等。
func (d *Dictator) release(p *preparation) {
	if p == nil {
		return
	}
	p.cancel()
	go func() {
		defer d.running.Done()
		<-p.done
		if p.run != nil {
			p.run.close()
		}
	}()
}

// swap 換掉預備中的程序並回傳舊的。only 不是 nil 時，只有目前那個就是它才換。
func (d *Dictator) swap(next, only *preparation) *preparation {
	d.mu.Lock()
	defer d.mu.Unlock()
	old := d.ready
	if only != nil && old != only {
		return nil
	}
	if next != nil && d.stopped {
		return next // Shutdown 已經收走 ready，不能再放新的
	}
	d.ready = next
	if next != nil {
		next.expire = time.AfterFunc(d.idle, func() { d.release(d.swap(nil, next)) })
	}
	if old != nil {
		old.expire.Stop()
	}
	return old
}

// Prepare 先啟動程序，讓使用者講話的時間蓋過啟動時間。立刻返回；失敗不回報，辨識時會再啟動。
func (d *Dictator) Prepare(model string) {
	if p := d.start(model); p != nil {
		d.release(d.swap(p, nil))
	}
}

// Discard 丟掉預備好的程序，例如使用者取消錄音。
func (d *Dictator) Discard() { d.release(d.swap(nil, nil)) }

// Shutdown 中止進行中的聽寫，並等程序與對話紀錄都清掉。
func (d *Dictator) Shutdown() {
	d.mu.Lock()
	d.stopped = true
	d.mu.Unlock()
	d.stop()
	d.Discard()
	d.running.Wait()
}

// Transcribe 把錄音轉成文字。不自動重試，避免多扣訂閱額度。失敗一律回 *stt.Error。
func (d *Dictator) Transcribe(ctx context.Context, model string, terms []string, audio []byte, mime string) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(d.ctx, cancel)()

	p := d.swap(nil, nil)
	if p != nil && !(p.model == model && p.usable(ctx)) {
		d.release(p)
		p = nil
	}
	if p == nil {
		if p = d.start(model); p == nil {
			return "", &stt.Error{Code: stt.CodeFailed}
		}
		p.usable(ctx)
	}
	defer d.release(p)
	select {
	case <-p.done:
	default:
		return "", dictationError(ctx.Err())
	}
	if p.err != nil {
		return "", dictationError(p.err)
	}
	text, err := p.run.transcribe(ctx, terms, audio, mime)
	if err != nil {
		return "", dictationError(err)
	}
	return text, nil
}

// usable 等啟動結束，回報程序是否還活著可用。
func (p *preparation) usable(ctx context.Context) bool {
	select {
	case <-p.done:
		return p.run != nil && p.run.client.failure() == nil
	case <-ctx.Done():
		return false
	}
}

// dictationError 把失敗歸類成代碼。日誌只有錯誤種類，不含文字與詞彙。
func dictationError(err error) error {
	slog.Info(fmt.Sprintf("[antigravity] 聽寫失敗: %v", err))
	var rpc *acpRPCError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return &stt.Error{Code: stt.CodeTimeout}
	case errors.Is(err, errModelUnavailable):
		return &stt.Error{Code: stt.CodeModel}
	case errors.As(err, &rpc) && (strings.Contains(rpc.Message, "RESOURCE_EXHAUSTED") || strings.Contains(strings.ToLower(rpc.Message), "quota")):
		return &stt.Error{Code: stt.CodeQuota}
	case errors.As(err, &rpc) && rpc.Code == -32000: // ACP 定義的「需要登入」
		return &stt.Error{Code: stt.CodeLoginRequired}
	}
	return &stt.Error{Code: stt.CodeFailed}
}
