// 密文卡的喚醒延後送出。使用者操作卡片時 agent 這一輪可能還沒收尾：agent 回 approval_pending 後還在寫回覆，
// 或 result 後程序仍活著、畫面已顯示閒置。此時不能插一則訊息，但也不能丟掉，否則 agent 收尾後就停在那裡。
// 先記在這裡，等這一輪成功收尾再送；送之前再確認 agent 沒有在同一輪自己輪詢處理掉。

package ws

import (
	"strings"
	"sync"
)

type deferredWake struct {
	text string
	// still 在送出前呼叫；回 false 表示 agent 已在同一輪處理掉，不必再叫它。nil 表示一律送。
	still func() bool
}

var deferredWakes struct {
	mu sync.Mutex
	m  map[string][]deferredWake // sessionID → 等這一輪收尾再送的喚醒
}

// deferWakeIfBusy：session 有任務登記時把喚醒記下並回 true，否則回 false 由呼叫端立即送出。
// 判斷與登記都持有 taskManager.mu，與 taskFinish 互斥：不會出現「判斷仍忙、收尾卻已經取走」而掉訊息。
func deferWakeIfBusy(sessionID string, w deferredWake) bool {
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	if _, ok := taskManager.tasks[sessionID]; !ok {
		return false
	}
	deferredWakes.mu.Lock()
	if deferredWakes.m == nil {
		deferredWakes.m = map[string][]deferredWake{}
	}
	deferredWakes.m[sessionID] = append(deferredWakes.m[sessionID], w)
	deferredWakes.mu.Unlock()
	return true
}

func takeDeferredWakes(sessionID string) []deferredWake {
	deferredWakes.mu.Lock()
	defer deferredWakes.mu.Unlock()
	ws := deferredWakes.m[sessionID]
	delete(deferredWakes.m, sessionID)
	return ws
}

// sendDeferredWakes 在一輪成功收尾、任務登記已解除後呼叫：送出仍有效的喚醒，多則併成一則，只多跑一輪。
func (h *wsConn) sendDeferredWakes() {
	var texts []string
	for _, w := range takeDeferredWakes(h.sessionID) {
		if w.still == nil || w.still() {
			texts = append(texts, w.text)
		}
	}
	if len(texts) > 0 {
		secretWake(h, strings.Join(texts, "\n"))
	}
}

// dropDeferredWakes：使用者中斷了這一輪，就不替他自動續跑。
func dropDeferredWakes(sessionID string) { takeDeferredWakes(sessionID) }

// approvalAwaitingAgent：核准已定案為 state，且 agent 還沒帶 approval_id 回來取用。
func approvalAwaitingAgent(sessionID, approvalID, state string) func() bool {
	return func() bool {
		s := secrets
		s.mu.Lock()
		defer s.mu.Unlock()
		a := s.approvals[approvalID]
		return a != nil && a.sessionID == sessionID && a.state == state
	}
}

// secretStoredUnused：密文仍在且還沒被用過。agent 若已在同一輪用掉它，就不必再提醒。
func secretStoredUnused(secretID string) func() bool {
	return func() bool {
		info, ok := secrets.vault.Info(secretID)
		return ok && info.UseCount == 0
	}
}

// secretCancelUnreported：取消的終態還沒被 request_secret 回報過，也沒有新的提示。
func secretCancelUnreported(secretID string) func() bool {
	return func() bool {
		s := secrets
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.results[secretID] == "cancelled" && s.bySecret[secretID] == nil
	}
}
