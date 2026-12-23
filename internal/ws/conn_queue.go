// wsConn 的佇列廣播與暫停。

package ws

import (
	"fmt"

	"log/slog"

	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/antigravity"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/claude"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/codex"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/cursor"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/kiro"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/kiroacp"
)

// broadcastQueueUnlocked 讀取目前佇列與暫停狀態並廣播 queue_update（呼叫端須已持有 dispatchLock(sessionID)）。
func broadcastQueueUnlocked(database *db.DB, sessionID string) {
	msg, err := queueUpdate(database, sessionID)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] queue update: %v", err))
		return
	}
	hub.Broadcast(sessionID, msg)
}

// BroadcastQueue 在 session dispatchLock 內讀取並廣播 queue_update，避免與進出列／編輯交錯產生舊快照亂序。
func BroadcastQueue(database *db.DB, sessionID string) {
	dl := dispatchLock(sessionID)
	dl.Lock()
	defer dl.Unlock()
	broadcastQueueUnlocked(database, sessionID)
}

func (h *wsConn) broadcastQueue() {
	broadcastQueueUnlocked(h.database, h.sessionID)
}

func (h *wsConn) pauseQueue() {
	if err := h.database.PauseQueueIfPending(h.sessionID); err != nil {
		slog.Info(fmt.Sprintf("[ws] PauseQueueIfPending: %v", err))
	}
	h.broadcastQueue()
}

// pauseQueueNow 在使用者按停止時一定暫停，即使當下佇列是空的。
// 否則稍後才改走排隊的插話會被 AcceptInput 清掉暫停並立刻開下一輪。
func (h *wsConn) pauseQueueNow() {
	if err := h.database.SetQueuePaused(h.sessionID, true); err != nil {
		slog.Info(fmt.Sprintf("[ws] SetQueuePaused: %v", err))
	}
	h.broadcastQueue()
}

// onQueueSync 回傳完整佇列快照；只有擁有者連線可用。
func (h *wsConn) onQueueSync() {
	if h.isGuest || h.roomWake || h.mcpAgent {
		h.send(serverMsg{Type: "error", Content: "只有擁有者可以同步完整佇列"})
		return
	}
	dl := dispatchLock(h.sessionID)
	dl.Lock()
	update, err := queueUpdate(h.database, h.sessionID)
	dl.Unlock()
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] queue_sync: %v", err))
		h.send(serverMsg{Type: "error", Content: "同步佇列失敗，請稍後再試"})
		return
	}
	h.send(update)
}
