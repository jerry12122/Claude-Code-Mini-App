// wsConn 回合中的授權與提問：askUser、ACP 授權、Codex 原生提問與 Claude 的 prompt-tool 橋接。

package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// confirmNotifyID：等授權一定要有人處理。由 MCP（mcp_token）發起的 run 沒有 tg_id，退回白名單唯一使用者；訪客不退回。
func (h *wsConn) confirmNotifyID() int64 {
	if h.tgUserID == 0 && !h.isGuest {
		id, _ := h.database.DefaultNotifyTgIDIfSingle()
		return id
	}
	return h.tgUserID
}

// askUser：中途授權共用流程（kiroacp 的 RequestPermission 與 Claude 的 --permission-prompt-tool 都走這裡）。
// 廣播 permission_request 給前端並阻塞，直到使用者 allow_once/deny_once 或 rctx 取消。
func (h *wsConn) askUser(rctx context.Context, tools any) bool {
	pe := &pendingPermEntry{ch: make(chan bool, 1), tools: tools}
	permSet(h.sessionID, pe)

	_ = h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusAwaitingConfirm)
	h.broadcast(serverMsg{Type: "status", Value: StateAwaitingConfirm})
	h.broadcast(serverMsg{Type: "permission_request", Tools: tools})
	notifyTaskAsync(h.botToken, h.confirmNotifyID(), h.notifyConfig(), tg.TaskAlert{
		SessionName: h.sess.Name,
		Outcome:     tg.OutcomeConfirm,
	})

	var allow bool
	select {
	case allow = <-pe.ch:
	case <-rctx.Done():
		allow = false
	}

	permClear(h.sessionID, pe)
	if rctx.Err() == nil {
		_ = h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusRunning)
		h.broadcast(serverMsg{Type: "status", Value: StateStreaming})
	}
	return allow
}

// requestACPPermission 把 ACP 的授權請求交給 askUser，再依 kind 把粗粒度 allow/deny 對應成該請求的 optionId（robust，不寫死 id）。
func (h *wsConn) requestACPPermission(rctx context.Context, req agent.PermissionRequest) string {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "工具授權請求"
	}
	allow := h.askUser(rctx, []map[string]string{{"tool_name": title}})
	if !allow && errors.Is(rctx.Err(), context.DeadlineExceeded) && taskIsActive(h.sessionID) {
		_ = h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusRunning)
		h.broadcast(serverMsg{Type: "status", Value: StateStreaming})
	}

	wantKinds := []string{"reject_once", "reject_always"}
	if allow {
		wantKinds = []string{"allow_once", "allow_always"}
	}
	for _, k := range wantKinds {
		for _, o := range req.Options {
			if o.Kind == k {
				return o.OptionID
			}
		}
	}
	if allow && h.agentType == agent.TypeKiroACP {
		for _, o := range req.Options {
			if !strings.HasPrefix(o.Kind, "reject") {
				return o.OptionID
			}
		}
	}
	return "" // deny / cancel
}

// nativeQuestionRequester 回傳 Codex questions 模式的 RequestQuestion；runCtx 是這一輪 runner 的 ctx。
func (h *wsConn) nativeQuestionRequester(runCtx context.Context) func(context.Context, []agent.Question) (map[string][]string, error) {
	return func(rctx context.Context, items []agent.Question) (map[string][]string, error) {
		q := newNativeQuestion(items)
		clear, err := h.publishQuestion(rctx, runCtx, q)
		if err != nil {
			return nil, err
		}
		defer clear()
		notifyTaskAsync(h.botToken, h.confirmNotifyID(), h.notifyConfig(), tg.TaskAlert{SessionName: h.sess.Name, Outcome: tg.OutcomeQuestion})
		select {
		case answer := <-q.nativeAnswers:
			return answer, rctx.Err()
		case <-rctx.Done():
			return nil, rctx.Err()
		}
	}
}

// askClaudeQuestion 處理 Claude 經 prompt-tool 送來的 AskUserQuestion。
func (h *wsConn) askClaudeQuestion(rctx context.Context, input json.RawMessage) (json.RawMessage, error) {
	q, err := newQuestion(input)
	if err != nil {
		return nil, err
	}
	clear, err := h.publishQuestion(rctx, rctx, q)
	if err != nil {
		return nil, err
	}
	defer clear()
	notifyTaskAsync(h.botToken, h.confirmNotifyID(), h.notifyConfig(), tg.TaskAlert{SessionName: h.sess.Name, Outcome: tg.OutcomeQuestion})
	select {
	case answer := <-q.ch:
		return answer, rctx.Err()
	case <-rctx.Done():
		return nil, rctx.Err()
	}
}

// setupClaudePermBridge 為這一輪 Claude run 寫出權限詢問 MCP 設定並登記授權通道。
// ok=false 表示橋接未啟用或設定檔建立失敗（已記 log），本輪不走權限詢問。
func (h *wsConn) setupClaudePermBridge(ctx context.Context, pm string, extra map[string]string) (asker *claudeAsker, audit *claudeAskAudit, cleanup func(), ok bool) {
	if _, _, enabled := claudePermMCP(); !enabled {
		return nil, nil, nil, false
	}
	cfgPath, rmCfg, err := h.ho.writeClaudeMCPConfig(h.sessionID, extra)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] perm mcp 設定檔建立失敗，略過權限詢問: %v", err))
		return nil, nil, nil, false
	}
	audit = newClaudeAskAudit(h.sessionID)
	autoAllow := func() bool {
		// 權限模式用本輪的 pm，不中途重讀；開關每次詢問才讀。
		return claudeAutoAllow(pm, func() (bool, error) {
			gs, err := h.database.GetGeneralSettings()
			if err != nil {
				return false, err
			}
			return gs.ClaudeAutoAllowAsk, nil
		})
	}
	a, unreg := registerClaudeAsker(h.sessionID, ctx, h.askUser, h.askClaudeQuestion, autoAllow, audit.record)
	extra[agent.ArgPermPromptConfig] = cfgPath
	return a, audit, func() { unreg(); rmCfg() }, true
}
