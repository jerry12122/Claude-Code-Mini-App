// wsConn：單一 WebSocket 連線的狀態與基本收發。

package ws

import (
	"context"
	"strings"
	"sync"

	fiberws "github.com/gofiber/contrib/websocket"

	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/antigravity"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/claude"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/codex"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/cursor"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/kiro"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/kiroacp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// wsConn 是單一 WebSocket 連線的狀態。原本是 NewHandler 裡的區域變數與閉包，
// 提出來後每個行為成為方法，依職責放在 conn_*.go。
type wsConn struct {
	database        *db.DB
	shellCfg        ShellOpts
	quotaSvc        *quota.Service
	notifyCfg       tg.NotifyConfig
	ho              handlerOptions
	c               *fiberws.Conn
	connectionCtx   context.Context
	sessionID       string
	closeReason     string // 讀取迴圈結束的原因，只給斷線紀錄用
	tgUserID        int64
	roomWake        bool
	mcpAgent        bool
	shareID         int64
	isGuest         bool
	quietPresence   bool
	guestNick       string
	author          string
	readOnly        bool
	sess            *db.Session
	mu              sync.Mutex
	agentType       string
	botToken        string
	agentSessionID  string
	isClaude        bool
	writer          *socketWriter
	shellTimeoutSec int
	drainIfIdle     func()
	resumeLaunched  bool
	dispatcher      *sessionDispatcher
	resumeQueue     func()
	steerStart      sync.Once
	steerMu         sync.Mutex
	steerQ          []clientMsg
	steerWake       chan struct{}
	pluginMu        sync.Mutex
	pluginCancel    context.CancelFunc // 取消上一則訊息還在跑的外掛
	sideID          string             // 進行中側問的 request_id；只在讀取迴圈讀寫
	sideCancel      context.CancelFunc
}

func filterGuestQueue(items []db.QueuedMessage, readOnly bool) []db.QueuedMessage {
	if readOnly || len(items) == 0 {
		return nil
	}
	var out []db.QueuedMessage
	for _, q := range items {
		// 工作室與跨 session 來源不屬於單一分享會話，一律不送給訪客。
		if q.SourceSessionID != "" || strings.HasPrefix(q.Author, "room-") || db.IsTaskReportAuthor(q.Author) {
			continue
		}
		out = append(out, q)
	}
	return out
}

func (h *wsConn) canUseCodexQuestions() bool {
	return !h.isGuest && !h.mcpAgent && !h.roomWake
}

func (h *wsConn) send(msg serverMsg) bool {
	if (msg.SecretPrompt != nil || msg.Approval != nil) && !h.canUseSecrets() {
		return true // 密文提示只給擁有者連線
	}
	if msg.Question != nil && msg.Question.Native && !h.canUseCodexQuestions() {
		return true
	}
	if h.isGuest {
		msg = redactGuestAutoAllows(msg)
		if msg.Handoff != nil {
			handoff := *msg.Handoff
			handoff.SystemInstruction = ""
			msg.Handoff = &handoff
		}
		if msg.Type == "sync" || msg.Type == "queue_update" {
			msg.Queue = filterGuestQueue(msg.Queue, h.readOnly)
			msg.TaskReportWaiting = false
			msg.PauseReason = ""
			// 擁有者的全域設定不屬於單一分享會話，一律不送給訪客。
			msg.QueueDelivery = ""
			msg.ReplyOptions = nil
		}
	}
	return h.writer.Send(msg)
}

func (h *wsConn) broadcast(msg serverMsg) {
	if msg.Type == "status" {
		msg = msg.withTaskTiming(h.sessionID)
	}
	hub.Broadcast(h.sessionID, msg)
}
