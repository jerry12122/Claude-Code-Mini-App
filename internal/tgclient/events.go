package tgclient

import (
	"log/slog"
	"strconv"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// Publisher 是 tgclient 推播給前端的出口。tgclient 註冊 runner，不得 import 傳輸層 ws，
// 由 server 建立 Manager 後以 SetPublisher 注入 ws 的實作。
type Publisher struct {
	Message         func(sessionID string, m *db.Message, replaces string)
	Delivery        func(sessionID, clientMessageID, delivery, errText string)
	Sync            func(sessionID string)
	SessionMessage  func(sessionID, msgType, content, role, author string, msgID int64, createdAt string)
	SessionsChanged func()
}

// 事件發布點：未注入時不推播；測試可替換以擷取事件。
var (
	publishMessage        = func(string, *db.Message, string) {}
	publishDelivery       = func(string, string, string, string) {}
	publishSync           = func(string) {}
	publishSessionMessage = func(string, string, string, string, string, int64, string) {}
	notifySessionsChanged = func() {}
)

// SetPublisher 設定推播出口；nil 欄位維持原本的設定。只在啟動時、Manager.Start 之前呼叫。
func SetPublisher(p Publisher) {
	if p.Message != nil {
		publishMessage = p.Message
	}
	if p.Delivery != nil {
		publishDelivery = p.Delivery
	}
	if p.Sync != nil {
		publishSync = p.Sync
	}
	if p.SessionMessage != nil {
		publishSessionMessage = p.SessionMessage
	}
	if p.SessionsChanged != nil {
		notifySessionsChanged = p.SessionsChanged
	}
}

// syncState 回報目前連線：已授權為 ready，否則 offline。沒有補漏中的第三態。
func (m *Manager) syncState() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.authState == AuthStateAuthorized && m.accountID != 0 {
		return SyncStateReady
	}
	return SyncStateOffline
}

// SessionSyncState 供 WS sync 使用（server 注入 ws）。歷史不在本機，狀態只反映有沒有登入。
func (m *Manager) SessionSyncState(string) string { return m.syncState() }

// SyncScope 以目前已授權帳號與 session 的 PeerUser 快取驗證 scope（server 注入 ws）。
// 未登入、帳號已切換（快取已清）或對象尚未解析時 ok=false，前端不得沿用舊帳號資料。
func (m *Manager) SyncScope(sessionID string) (accountID, peerID string, ok bool) {
	if m.db == nil {
		return "", "", false
	}
	s, err := m.db.GetSession(sessionID)
	if err != nil || s.AgentType != agent.TypeTelegram {
		return "", "", false
	}
	target := m.sessionTarget(s)
	if target == "" {
		return "", "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.authState != AuthStateAuthorized || m.accountID == 0 {
		return "", "", false
	}
	id := m.userIDs[target]
	if id == 0 {
		if n, e := strconv.ParseInt(target, 10, 64); e == nil && n > 0 {
			id = n
		}
	}
	if id == 0 {
		return "", "", false
	}
	return strconv.FormatInt(m.accountID, 10), strconv.FormatInt(id, 10), true
}

// announceAll 通知所有 Telegram session：帳號切換或斷線後前端要丟掉舊 scope。
func (m *Manager) announceAll() { m.announce(func(string, string) bool { return true }) }

func (m *Manager) announce(match func(account, peer string) bool) {
	if m.db == nil {
		return
	}
	sessions, err := m.db.ListSessions()
	if err != nil {
		slog.Warn("[telegram] 讀取會話失敗", "error", err)
		return
	}
	for _, s := range sessions {
		if s.AgentType != agent.TypeTelegram {
			continue
		}
		a, p, ok := m.SyncScope(s.ID)
		if !ok || match(a, p) {
			publishSync(s.ID)
		}
	}
}

// publishLive 把一則即時私聊轉成與歷史頁相同的 DTO 推給綁定的 session。不寫資料庫。
func (m *Manager) publishLive(msg *db.Message, replaces string) {
	if msg == nil || msg.Telegram == nil {
		return
	}
	peerID, err := strconv.ParseInt(msg.Telegram.PeerID, 10, 64)
	if err != nil {
		return
	}
	ids, err := m.boundSessionIDs(peerID)
	if err != nil || len(ids) == 0 {
		return
	}
	for _, sid := range ids {
		out := *msg
		out.SessionID = sid
		if len(msg.Attachments) > 0 {
			cp := append([]db.Attachment(nil), msg.Attachments...)
			for i := range cp {
				cp[i].URL = tgMediaURL(sid, msg.Telegram.MessageID)
			}
			out.Attachments = cp
		}
		publishMessage(sid, &out, replaces)
	}
}
