package ws

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/plugins"
)

// canRunPlugins：只有擁有者的聊天畫面。背景連線（quietPresence）沒有畫面可以顯示結果，跑了只是浪費額度；
// Telegram 會話的訊息是傳給真人的私訊，不交給外掛。
func (h *wsConn) canRunPlugins() bool {
	return !h.isGuest && !h.mcpAgent && !h.roomWake && !h.quietPresence && h.agentType != agent.TypeTelegram
}

// startPlugins 在背景執行已啟用的外掛，結果只送回這條連線。
// 新訊息會取代還沒跑完的上一則：畫面只顯示最新一則的結果。
func (h *wsConn) startPlugins(msg clientMsg) {
	ctx, cancel := context.WithCancel(h.connectionCtx)
	h.pluginMu.Lock()
	if h.pluginCancel != nil {
		h.pluginCancel()
	}
	h.pluginCancel = cancel
	h.pluginMu.Unlock()
	// 舊客戶端沒有 request_id，結果對不回是哪一則訊息。
	if msg.RequestID == "" || strings.TrimSpace(msg.Data) == "" {
		return
	}
	// 資料庫在這裡讀完，不留給背景：連線關閉時沒有人等背景工作，那時資料庫可能正要關。
	enabled, err := h.database.EnabledPlugins()
	if err != nil {
		slog.Warn("[plugins] 讀取啟用狀態失敗", "err", err)
		return
	}
	if len(enabled) == 0 {
		return
	}
	sess, err := h.database.GetSession(h.sessionID)
	if err != nil {
		slog.Warn("[plugins] 讀取會話失敗", "session", h.sessionID, "err", err)
		return
	}
	go h.runPlugins(ctx, msg, enabled, sess)
}

func (h *wsConn) runPlugins(ctx context.Context, msg clientMsg, enabled map[string]bool, sess *db.Session) {
	dir, err := plugins.Dir()
	if err != nil {
		slog.Warn("[plugins] 找不到外掛資料夾", "err", err)
		return
	}
	list, err := plugins.List(dir)
	if err != nil {
		slog.Warn("[plugins] 讀取外掛失敗", "err", err)
		return
	}
	cwd, err := resolveShellWorkDir(sess)
	if err != nil {
		cwd = filepath.Dir(dir) // 會話沒有可用的工作目錄時，用伺服器的工作目錄
	}
	in := plugins.Input{SessionID: h.sessionID, Cwd: cwd, PermissionMode: sess.PermissionMode, Prompt: msg.Data}
	for _, p := range list {
		if !enabled[p.Name] {
			continue
		}
		for _, hook := range p.Hooks {
			go func() {
				text, err := plugins.Run(ctx, p, hook, in)
				switch {
				case ctx.Err() != nil: // 被新訊息取代或連線已關閉
				case err != nil:
					slog.Warn("[plugins] 執行失敗", "plugin", p.Name, "err", err)
				case text != "":
					h.send(serverMsg{Type: "plugin_message", RequestID: msg.RequestID, Value: p.Name, Content: text})
				}
			}()
		}
	}
}
