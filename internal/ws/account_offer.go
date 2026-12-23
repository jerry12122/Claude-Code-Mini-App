package ws

import (
	"context"
	"math"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
)

// 額度用完時提醒用同一個 agent 的其他帳號開新會話接手。只提醒，不自動開；
// 使用者按下後前端打開新建會話表單，原會話的帳號、佇列與額度自動續跑都不改。

type accountCandidate struct {
	Name    string   `json:"name"`
	Label   string   `json:"label,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
}

type accountOffer struct {
	Account    string             `json:"account"`
	Label      string             `json:"label"`
	Window     string             `json:"window,omitempty"`
	ResetsAt   string             `json:"resets_at,omitempty"`
	Candidates []accountCandidate `json:"candidates"`
	// ResendText 是額度用完而失敗的那則訊息；空字串代表是佇列被額度守門暫停。
	ResendText string `json:"resend_text,omitempty"`
	// MCPEnabled：接手草稿可以叫新會話用 get_messages 讀原會話；否則前端帶入有限歷史。
	MCPEnabled bool `json:"mcp_enabled,omitempty"`
}

func snapshotMaxPercent(snap quota.Snapshot) (float64, bool) {
	best, ok := 0.0, false
	for _, w := range snap.Windows {
		if w.Percent == nil || math.IsNaN(*w.Percent) || math.IsInf(*w.Percent, 0) {
			continue
		}
		if !ok || *w.Percent > best {
			best, ok = *w.Percent, true
		}
	}
	return best, ok
}

// exhaustedWindow 回傳已用滿（或達門檻）的額度視窗名稱與重設時間。
func exhaustedWindow(snap quota.Snapshot, threshold float64) (label, resetsAt string, ok bool) {
	if snap.Stale {
		return "", "", false
	}
	for _, w := range snap.Windows {
		if w.Percent == nil || *w.Percent < threshold {
			continue
		}
		label = w.Label
		if label == "" {
			label = w.Key
		}
		return label, w.ResetsAt, true
	}
	return "", "", false
}

// buildAccountOffer 列出可以接手的帳號：同一個 agent、不是目前這個、已登入（或看不出來）、
// 快取的額度沒有達門檻。沒有候選時回 nil。只讀額度快取，不另外去抓。
func buildAccountOffer(svc *quota.Service, agentType, current string, threshold float64) *accountOffer {
	if svc == nil || !agent.SupportsAccounts(agentType) {
		return nil
	}
	defs, err := ListAccountDefs()
	if err != nil {
		return nil
	}
	// current 為空字串＝這個會話用伺服器預設登入，不是預設帳號；
	// 不能換成預設帳號，否則預設帳號會被當成「目前這個」而不列進候選。
	offer := &accountOffer{Account: current, Label: launchAgentLabel(agentType, current)}
	for _, d := range defs {
		if d.Agent != agentType || d.Name == current {
			continue
		}
		acc, err := d.Resolve("")
		if err != nil || agent.AccountLoginStatus(agentType, acc) == agent.LoginNo {
			continue
		}
		c := accountCandidate{Name: d.Name, Label: d.Label}
		if p, ok := snapshotMaxPercent(svc.Get(QuotaKey(agentType, d.Name))); ok {
			if p >= threshold {
				continue
			}
			c.Percent = &p
		}
		offer.Candidates = append(offer.Candidates, c)
	}
	if len(offer.Candidates) == 0 {
		return nil
	}
	return offer
}

// offerAccountSwitch 在額度用完時廣播接手提醒。resend 為額度用完而失敗的那則訊息。
// refresh 為 true 時先更新這個帳號的額度快取（回合失敗時快取可能還是舊的）。
func (h *wsConn) offerAccountSwitch(threshold float64, resend string, refresh bool) {
	if h.quotaSvc == nil || h.isGuest {
		return
	}
	s, err := h.database.GetSession(h.sessionID)
	if err != nil {
		return
	}
	key := QuotaKey(s.AgentType, s.AgentProfile)
	snap := h.quotaSvc.Get(key)
	if refresh {
		if fresh, err := h.quotaSvc.RefreshAfterRun(context.Background(), key); err == nil {
			snap = fresh
		}
	}
	label, resetsAt, ok := exhaustedWindow(snap, threshold)
	if !ok {
		return
	}
	offer := buildAccountOffer(h.quotaSvc, s.AgentType, s.AgentProfile, threshold)
	if offer == nil {
		return
	}
	offer.Window, offer.ResetsAt, offer.ResendText = label, resetsAt, resend
	handoffCfg.mu.Lock()
	offer.MCPEnabled = handoffCfg.start != nil
	handoffCfg.mu.Unlock()
	h.broadcast(serverMsg{Type: "account_switch_offer", AccountOffer: offer})
}

// guardThreshold 回傳目前額度守門的門檻；守門關閉時用 100（只有用滿才提醒）。
func (h *wsConn) guardThreshold() float64 {
	if h.ho.quotaGuardSettings != nil {
		if enabled, p := h.ho.quotaGuardSettings(); enabled && p > 0 {
			return p
		}
		return 100
	}
	if h.ho.quotaGuardPercent > 0 {
		return h.ho.quotaGuardPercent
	}
	return 100
}
