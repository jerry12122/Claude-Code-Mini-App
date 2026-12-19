package ws

import (
	"context"
	"math"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
)

// 額度用完時提醒切換到同一個 agent 的其他帳號繼續。只提醒，不自動切；
// 使用者按下後前端走 POST /sessions/:id/launch（帶著對話過去），再重送失敗的訊息或恢復佇列。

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

// buildAccountOffer 列出可以切過去的帳號：同一個 agent、不是目前這個、已登入（或看不出來）、
// 快取的額度沒有達門檻。沒有候選時回 nil。只讀額度快取，不另外去抓。
func buildAccountOffer(svc *quota.Service, agentType, current string, threshold float64) *accountOffer {
	if svc == nil || !agent.SupportsAccounts(agentType) {
		return nil
	}
	defs, err := ListAccountDefs()
	if err != nil {
		return nil
	}
	if current == "" {
		current = agent.DefaultAccountName(defs, agentType)
	}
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

// offerAccountSwitch 在額度用完時廣播切換提醒。resend 為額度用完而失敗的那則訊息。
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
