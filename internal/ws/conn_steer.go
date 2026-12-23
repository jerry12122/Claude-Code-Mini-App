// 回合進行中把使用者訊息交給正在跑、且宣告能插話的 runner。

package ws

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"log/slog"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// steerAckTimeout：等 runner 確認插話的上限。測試可縮短。
var steerAckTimeout = 10 * time.Second

// steerAckGrace：stdin 已關或回合取消時，若已經開始寫，再等這麼久讓 Ack 回來。
var steerAckGrace = 200 * time.Millisecond

var errSteerNotStarted = fmt.Errorf("runner 還沒開始寫入插話")

// errSteerAckUnknown 只由 deliverSteer 在沒等到 Ack 時產生。Ack 帶回的錯誤一律改排隊。
var errSteerAckUnknown = errors.New("插話已開始寫入但尚未確認")

type steerInbox struct {
	ch     chan agent.SteerRequest
	turn   *runTurn
	closed atomic.Bool
	done   chan struct{}
	once   sync.Once
}

func (b *steerInbox) markClosed() {
	if b == nil {
		return
	}
	b.closed.Store(true)
	b.once.Do(func() { close(b.done) })
}

var steerInboxes sync.Map // sessionID → *steerInbox

func registerSteerInbox(sessionID string, box *steerInbox) {
	steerInboxes.Store(sessionID, box)
}

func unregisterSteerInbox(sessionID string, box *steerInbox) {
	steerInboxes.CompareAndDelete(sessionID, box)
}

func lookupSteerInbox(sessionID string) *steerInbox {
	v, ok := steerInboxes.Load(sessionID)
	if !ok {
		return nil
	}
	return v.(*steerInbox)
}

type steerInflight struct {
	done    chan struct{}
	mu      sync.Mutex
	replies []serverMsg
}

func (f *steerInflight) add(msg serverMsg) {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.replies = append(f.replies, msg)
	f.mu.Unlock()
}

func (f *steerInflight) snapshot() []serverMsg {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]serverMsg(nil), f.replies...)
}

var steerInflightReqs sync.Map // session\x00actor\x00requestID → *steerInflight

func steerInflightKey(sessionID, actor, requestID string) string {
	return sessionID + "\x00" + actor + "\x00" + requestID
}

func (h *wsConn) onSteer(msg clientMsg) {
	h.dispatcher.Steer(msg)
}

func (h *wsConn) enqueueSteer(msg clientMsg) {
	h.steerStart.Do(h.startSteerLoop)
	h.steerMu.Lock()
	h.steerQ = append(h.steerQ, msg)
	h.steerMu.Unlock()
	select {
	case h.steerWake <- struct{}{}:
	default:
	}
}

func (h *wsConn) startSteerLoop() {
	h.steerWake = make(chan struct{}, 1)
	go h.steerLoop()
}

func (h *wsConn) steerLoop() {
	for {
		select {
		case <-h.steerDone():
			return
		case <-h.steerWake:
			for {
				h.steerMu.Lock()
				if len(h.steerQ) == 0 {
					h.steerMu.Unlock()
					break
				}
				msg := h.steerQ[0]
				h.steerQ = h.steerQ[1:]
				h.steerMu.Unlock()
				h.onSteer(msg)
			}
		}
	}
}

func (h *wsConn) steerDone() <-chan struct{} {
	if h.connectionCtx == nil {
		return nil
	}
	return h.connectionCtx.Done()
}

func (d *sessionDispatcher) Steer(input clientMsg) {
	reject := func(err error) {
		kind := "error"
		if input.RequestID != "" {
			kind = "input_rejected"
		}
		d.reply(serverMsg{Type: kind, RequestID: input.RequestID, Content: err.Error()})
	}
	if len(input.RequestID) > 128 {
		reject(fmt.Errorf("訊息 ID 不可超過 128 bytes"))
		return
	}
	if strings.TrimSpace(input.Data) == "" && len(input.AttachmentIDs) == 0 {
		reject(fmt.Errorf("請輸入訊息或加入附件"))
		return
	}
	release, err := admitWork()
	if err != nil {
		d.reply(updateInProgressMsg(input.RequestID))
		return
	}
	defer release()

	if input.RequestID != "" {
		key := steerInflightKey(d.sessionID, d.actor, input.RequestID)
		flight := &steerInflight{done: make(chan struct{})}
		if actual, loaded := steerInflightReqs.LoadOrStore(key, flight); loaded {
			prev := actual.(*steerInflight)
			<-prev.done
			accepted, accErr := d.database.InputAccepted(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs)
			if accErr != nil {
				reject(accErr)
				return
			}
			if accepted {
				d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID, Value: "steer"})
				return
			}
			if replies := prev.snapshot(); len(replies) > 0 {
				for _, msg := range replies {
					d.reply(msg)
				}
				return
			}
			reject(fmt.Errorf("插話沒有完成，請再試一次"))
			return
		}
		origReply := d.reply
		d.reply = func(msg serverMsg) bool {
			flight.add(msg)
			return origReply(msg)
		}
		defer func() {
			d.reply = origReply
			close(flight.done)
			steerInflightReqs.CompareAndDelete(key, flight)
		}()
	}

	dl := dispatchLock(d.sessionID)
	dl.Lock()
	locked := true
	defer func() {
		if locked {
			dl.Unlock()
		}
	}()

	if input.RequestID != "" {
		accepted, err := d.database.InputAccepted(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs)
		if err != nil {
			reject(err)
			return
		}
		if accepted {
			d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID, Value: "steer"})
			return
		}
	}

	if !d.canSteerNow() {
		locked = false
		dl.Unlock()
		d.fallbackSteerToQueue(input)
		return
	}
	box := lookupSteerInbox(d.sessionID)
	if box == nil || box.turn == nil || box.closed.Load() {
		locked = false
		dl.Unlock()
		d.fallbackSteerToQueue(input)
		return
	}
	prompt, err := attachmentPrompt(d.database, d.sessionID, input.Data, input.AttachmentIDs)
	if err != nil {
		reject(err)
		return
	}
	if d.author != "" {
		prompt = "[" + db.RoomMessageAuthor(d.author) + "] " + prompt
	}
	// 同一把鎖內：結束舊回覆列 → 寫入插話列 → 建新的回覆列。寫入失敗就刪掉插話列。
	prevReplyID := box.turn.msgID
	steerMsg, err := box.turn.beginSteer(input.Data, input.AttachmentIDs, d.author)
	if err != nil {
		reject(err)
		return
	}
	replyID := int64(0)
	if box.turn.msgID != prevReplyID {
		replyID = box.turn.msgID
	}
	// 等 Ack 時放開 dispatchLock，避免 BroadcastQueue 與排程被同一個會話卡住。
	locked = false
	dl.Unlock()

	started := &atomic.Bool{}
	phase := &atomic.Int32{}
	if err := deliverSteer(box, prompt, started, phase, nil); err != nil {
		if steerResultUnknown(err, phase) {
			// 逾時而且已經開始寫，不知道 CLI 有沒有收到，不能再排一次。
			box.turn.broadcastSteer(steerMsg, replyID)
			if input.RequestID != "" {
				if _, recErr := d.database.RecordInputReceipt(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs); recErr != nil {
					slog.Info(fmt.Sprintf("[ws] steer receipt: %v", recErr))
				}
				d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID, Value: "steer"})
			}
			d.reply(serverMsg{Type: "steer_result", RequestID: input.RequestID, Value: "steer"})
			return
		}
		// 只刪插話列。附件留給接著的排隊，這時還沒有佇列引用，傳 ID 會把附件列一起刪掉。
		if delErr := d.database.DeleteImageMessage(d.sessionID, steerMsg.ID, nil); delErr != nil {
			slog.Info(fmt.Sprintf("[ws] 撤回未送出的插話: %v", delErr))
		}
		d.fallbackSteerToQueue(input)
		return
	}
	box.turn.broadcastSteer(steerMsg, replyID)
	if input.RequestID != "" {
		if _, err := d.database.RecordInputReceipt(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs); err != nil {
			slog.Info(fmt.Sprintf("[ws] steer receipt: %v", err))
		}
		d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID, Value: "steer"})
	}
	d.reply(serverMsg{Type: "steer_result", RequestID: input.RequestID, Value: "steer"})
}

func deliverSteer(box *steerInbox, prompt string, started *atomic.Bool, phase *atomic.Int32, writtenUUID *string) error {
	if box == nil || box.closed.Load() {
		return fmt.Errorf("stdin 已關閉")
	}
	ack := make(chan error, 1)
	req := agent.SteerRequest{Text: prompt, Ack: ack, Started: started, Phase: phase, WrittenUUID: writtenUUID}
	if !sendSteerReq(box, req) {
		return fmt.Errorf("stdin 已關閉")
	}
	timer := time.NewTimer(steerAckTimeout)
	defer timer.Stop()
	select {
	case err := <-ack:
		return err
	case <-box.done:
		return ackAfterClose(ack, phase)
	case <-steerCanceled(box):
		return ackAfterClose(ack, phase)
	case <-timer.C:
		if req.HasStarted() {
			select {
			case err := <-ack:
				return err
			default:
				return errSteerAckUnknown
			}
		}
		if req.Withdraw() {
			return errSteerNotStarted
		}
		select {
		case err := <-ack:
			return err
		default:
			return errSteerAckUnknown
		}
	}
}

func steerPhaseStarted(phase *atomic.Int32) bool {
	return phase != nil && phase.Load() == 1
}

func steerResultUnknown(err error, phase *atomic.Int32) bool {
	return errors.Is(err, errSteerAckUnknown) && steerPhaseStarted(phase)
}

func ackAfterClose(ack <-chan error, phase *atomic.Int32) error {
	select {
	case err := <-ack:
		return err
	default:
	}
	if !steerPhaseStarted(phase) {
		return fmt.Errorf("stdin 已關閉")
	}
	timer := time.NewTimer(steerAckGrace)
	defer timer.Stop()
	select {
	case err := <-ack:
		return err
	case <-timer.C:
		select {
		case err := <-ack:
			return err
		default:
			return errSteerAckUnknown
		}
	}
}

func steerCanceled(box *steerInbox) <-chan struct{} {
	if box == nil || box.turn == nil || box.turn.ctx == nil {
		return nil
	}
	return box.turn.ctx.Done()
}

func sendSteerReq(box *steerInbox, req agent.SteerRequest) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	select {
	case box.ch <- req:
		return true
	case <-box.done:
		return false
	case <-steerCanceled(box):
		return false
	default:
		return false
	}
}

func (d *sessionDispatcher) fallbackSteerToQueue(input clientMsg) {
	input.Type = "input"
	d.reply(serverMsg{Type: "steer_result", RequestID: input.RequestID, Value: "queue"})
	paused, err := d.database.QueuePaused(d.sessionID)
	if err == nil && paused {
		d.queueSteerWithoutResume(input)
		return
	}
	d.Dispatch(input)
}

func (d *sessionDispatcher) queueSteerWithoutResume(input clientMsg) {
	reject := func(err error) {
		kind := "error"
		if input.RequestID != "" {
			kind = "input_rejected"
		}
		d.reply(serverMsg{Type: kind, RequestID: input.RequestID, Content: err.Error()})
	}
	if input.RequestID != "" {
		if _, err := d.database.AcceptInputKeepPaused(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs); err != nil {
			reject(err)
			return
		}
		d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID})
		d.broadcastQueue()
		return
	}
	if _, err := d.database.EnqueueMessageKeepPaused(d.sessionID, input.Data, d.author, input.AttachmentIDs...); err != nil {
		reject(err)
		return
	}
	d.broadcastQueue()
}

func (d *sessionDispatcher) canSteerNow() bool {
	s, err := d.database.GetSession(d.sessionID)
	if err != nil || s == nil {
		return false
	}
	if !agent.AgentSupportsSteer(s.AgentType) {
		return false
	}
	if !taskIsActive(d.sessionID) || runNowPending(d.sessionID) != nil {
		return false
	}
	if _, permission := permPending(d.sessionID); permission || questionPending(d.sessionID) != nil {
		return false
	}
	if strings.TrimSpace(s.PendingDenials) != "" || strings.TrimSpace(s.ShellPending) != "" {
		return false
	}
	if shellTaskActive(d.sessionID) || peekShellPending(d.sessionID) != nil {
		return false
	}
	box := lookupSteerInbox(d.sessionID)
	return box != nil && !box.closed.Load()
}

// beginSteer 在同一把鎖內依序結束舊回覆列、寫入插話列、建立新的回覆列。
// 廣播留到 stdin 寫入成功之後，失敗時由呼叫端刪掉這則插話。
func (t *runTurn) beginSteer(content string, attachmentIDs []string, author string) (*db.Message, error) {
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	split := t.steerSplitOpenLocked() && t.content != nil
	if split {
		_ = t.content.Flush()
		t.rotateAssistantLocked()
	}
	m, err := t.h.database.AddSteerMessage(t.h.sessionID, content, author, attachmentIDs)
	if err != nil {
		return nil, err
	}
	if split {
		msgID, err := t.h.database.CreatePendingMessage(t.h.sessionID)
		if err != nil {
			slog.Info(fmt.Sprintf("[ws] CreatePendingMessage (steer): %v", err))
			return m, nil
		}
		taskSetMsgID(t.h.sessionID, t.msgID, msgID)
		t.msgID = msgID
		t.content = &messageBuffer{write: func(text string) error { return t.h.database.AppendMessageContent(t.msgID, text) }, send: t.h.broadcast}
	}
	return m, nil
}

// beginTaskReportSteer 把任務回報插進目前這一輪。不標 steer、不切開回覆，避免畫面出現空白泡泡。
func (t *runTurn) beginTaskReportSteer(content, author, stamps string) (*db.Message, error) {
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	return t.h.database.AddTaskReportMessage(t.h.sessionID, content, author, stamps)
}

func (t *runTurn) steerSplitOpenLocked() bool {
	if t.steerBox == nil || t.steerBox.closed.Load() || t.succeeded || t.runFailed {
		return false
	}
	t.lingerMu.Lock()
	ended := t.runEnded
	t.lingerMu.Unlock()
	return !ended
}

func (t *runTurn) broadcastSteer(m *db.Message, replyID int64) {
	if m == nil {
		return
	}
	if db.IsTaskReportAuthor(m.Author) {
		return
	}
	t.h.broadcast(serverMsg{
		Type: "user_message", ID: m.ID, Content: m.Content, CreatedAt: m.CreatedAt,
		Attachments: m.Attachments, Author: m.Author, Kind: m.Kind, ReplyID: replyID,
	})
}

func (t *runTurn) rotateAssistantLocked() {
	h := t.h
	if t.msgID == 0 {
		return
	}
	if err := h.database.FinalizeMessage(t.msgID); err != nil {
		slog.Info(fmt.Sprintf("[ws] FinalizeMessage (steer): %v", err))
	}
	_ = h.database.DeleteEmptyMessage(t.msgID)
}
