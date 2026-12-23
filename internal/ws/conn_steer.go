// 回合進行中把使用者訊息交給正在跑、且宣告能插話的 runner。

package ws

import (
	"fmt"
	"strings"
	"sync"

	"log/slog"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type steerInbox struct {
	ch   chan string
	turn *runTurn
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

func (h *wsConn) onSteer(msg clientMsg) {
	h.dispatcher.Steer(msg)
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
	if box == nil || box.turn == nil {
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
	// 先切出新的回覆列，再把文字交給 runner。反過來的話，runner 可能在切列前就把後續文字寫進舊列。
	box.turn.acceptSteer(input.Data, input.AttachmentIDs, d.author)
	if !trySendSteer(box.ch, prompt) {
		locked = false
		dl.Unlock()
		d.reply(serverMsg{Type: "error", RequestID: input.RequestID, Content: "這一輪已結束，插話沒有送進 agent"})
		return
	}
	if input.RequestID != "" {
		if _, err := d.database.RecordInputReceipt(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs); err != nil {
			slog.Info(fmt.Sprintf("[ws] steer receipt: %v", err))
		}
		d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID, Value: "steer"})
	}
	d.reply(serverMsg{Type: "steer_result", RequestID: input.RequestID, Value: "steer"})
}

func trySendSteer(ch chan string, prompt string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	select {
	case ch <- prompt:
		return true
	default:
		return false
	}
}

func (d *sessionDispatcher) fallbackSteerToQueue(input clientMsg) {
	input.Type = "input"
	d.reply(serverMsg{Type: "steer_result", RequestID: input.RequestID, Value: "queue"})
	d.Dispatch(input)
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
	return lookupSteerInbox(d.sessionID) != nil
}

func (t *runTurn) acceptSteer(content string, attachmentIDs []string, author string) {
	h := t.h
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	if t.content != nil {
		_ = t.content.Flush()
	}
	t.rotateAssistantLocked()
	m, err := h.database.AddSteerMessage(h.sessionID, content, author, attachmentIDs)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] AddSteerMessage: %v", err))
		h.broadcast(serverMsg{Type: "error", Content: err.Error()})
		return
	}
	h.broadcast(serverMsg{
		Type: "user_message", ID: m.ID, Content: m.Content, CreatedAt: m.CreatedAt,
		Attachments: m.Attachments, Author: m.Author, Kind: m.Kind,
	})
	msgID, err := h.database.CreatePendingMessage(h.sessionID)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] CreatePendingMessage (steer): %v", err))
		return
	}
	taskSetMsgID(h.sessionID, t.msgID, msgID)
	t.msgID = msgID
	t.content = &messageBuffer{write: func(text string) error { return h.database.AppendMessageContent(t.msgID, text) }, send: h.broadcast}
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
