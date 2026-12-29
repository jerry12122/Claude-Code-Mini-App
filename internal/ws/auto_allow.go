package ws

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// appendAutoAllow 把自動允許紀錄掛在當下這則回覆，不寫進正文、也不把狀態切成 STREAMING。
// 可能從 MCP goroutine 呼叫，所以拿 steerMu，插話切開回覆時才不會掛錯則。
func (t *runTurn) appendAutoAllow(toolName, note, content string) {
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	t.appendAutoAllowLocked(toolName, note, content)
}

func (t *runTurn) appendAutoAllowLocked(toolName, note, content string) {
	if t.msgID == 0 {
		return
	}
	h := t.h
	if t.content != nil {
		if err := t.content.Flush(); err != nil {
			slog.Info(fmt.Sprintf("[ws] Flush (auto allow): %v", err))
		}
	}
	t.ensureParagraphBreakLocked()
	rec := db.AutoAllow{
		Tool:    toolName,
		Note:    note,
		Content: content,
		At:      time.Now().UTC().Format("2006-01-02 15:04:05"),
	}
	items, err := h.database.AppendMessageAutoAllow(t.msgID, rec)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] AppendMessageAutoAllow: %v", err))
		return
	}
	saved := items[len(items)-1]
	h.broadcast(serverMsg{Type: "auto_allow", ID: t.msgID, AutoAllow: &saved, AutoAllowCount: len(items)})
}

// ensureParagraphBreakLocked 在已有正文且尚未分段時補空行，取代舊提示前後的空行。
func (t *runTurn) ensureParagraphBreakLocked() {
	if t.content == nil {
		return
	}
	text, err := t.h.database.MessageContent(t.msgID)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] MessageContent (auto allow): %v", err))
		return
	}
	if strings.TrimSpace(text) == "" || strings.HasSuffix(text, "\n\n") {
		return
	}
	sep := "\n\n"
	if strings.HasSuffix(text, "\n") {
		sep = "\n"
	}
	if err := t.content.Append(sep, serverMsg{Type: "delta", Content: sep}); err != nil {
		slog.Info(fmt.Sprintf("[ws] AppendMessageContent (auto allow sep): %v", err))
		return
	}
	if err := t.content.Flush(); err != nil {
		slog.Info(fmt.Sprintf("[ws] Flush (auto allow sep): %v", err))
	}
}

func redactGuestAutoAllows(msg serverMsg) serverMsg {
	if msg.AutoAllow != nil {
		trimmed := db.TruncateAutoAllowsForGuest([]db.AutoAllow{*msg.AutoAllow})
		msg.AutoAllow = &trimmed[0]
	}
	if len(msg.AutoAllows) > 0 {
		msg.AutoAllows = db.TruncateAutoAllowsForGuest(msg.AutoAllows)
	}
	if len(msg.Messages) == 0 {
		return msg
	}
	var rows []syncMsgRow
	if err := json.Unmarshal(msg.Messages, &rows); err != nil {
		return msg
	}
	changed := false
	for i := range rows {
		if len(rows[i].AutoAllows) == 0 {
			continue
		}
		rows[i].AutoAllows = db.TruncateAutoAllowsForGuest(rows[i].AutoAllows)
		changed = true
	}
	if !changed {
		return msg
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return msg
	}
	msg.Messages = raw
	return msg
}
