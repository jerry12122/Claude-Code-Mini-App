package ws

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func withWSQuery(rawURL, q string) string {
	if strings.Contains(rawURL, "?") {
		return rawURL + "&" + q
	}
	return rawURL + "?" + q
}

func liveConnCount(sessionID string) int {
	liveConns.mu.Lock()
	defer liveConns.mu.Unlock()
	return len(liveConns.m[sessionID])
}

func TestOwnerQuietWS_StandaloneNoPresenceAndSyncState(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSession("quiet-standalone", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "claude", "舊回覆", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.MarkSessionManualUnread(s.ID); err != nil {
		t.Fatal(err)
	}
	beforeSess, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	q1, err := database.EnqueueMessage(s.ID, "待刪佇列", "")
	if err != nil {
		t.Fatal(err)
	}
	q2, err := database.EnqueueMessage(s.ID, "顯式執行", "room-user:r1")
	if err != nil {
		t.Fatal(err)
	}

	_, ga := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "訪客甲", time.Hour)
	guest := dialClient(t, dial(s.ID, ga.Guest.Token))
	guest.await(t, "guest sync", isType("sync"))

	quiet := dialClient(t, withWSQuery(dial(s.ID, ""), "sync_messages=0"))
	syncMsg := quiet.await(t, "quiet sync", isType("sync"))

	if msgs, _ := syncMsg["messages"].([]any); len(msgs) != 0 {
		t.Fatalf("sync_messages=0 應回傳 messages=[], got %v", syncMsg["messages"])
	}
	if queue, _ := syncMsg["queue"].([]any); len(queue) != 2 {
		t.Fatalf("應回傳完整佇列 2 筆, got %d", len(queue))
	}
	if got := presenceNames(s.ID); slices.Contains(got, ownerDisplayName) || strings.Join(got, ",") != "訪客甲" {
		t.Fatalf("背景 owner 不應出現在線名單, got %v", got)
	}
	guest.barrier(t)
	if got := guest.count(presenceEvent("join", ownerDisplayName)); got != 0 {
		t.Fatalf("live guest 不應收到背景 owner join, got %d", got)
	}
	if taskIsActive(s.ID) || claudeMessages(database, s.ID) != 1 || queueLen(database, s.ID) != 2 {
		t.Fatalf("連線本身不應觸發 Drain 或 agent turn: active=%v claude=%d queue=%d",
			taskIsActive(s.ID), claudeMessages(database, s.ID), queueLen(database, s.ID))
	}
	sessAfterConnect, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sessAfterConnect.LastReadAt != beforeSess.LastReadAt || sessAfterConnect.ManualUnread != beforeSess.ManualUnread || sessAfterConnect.UnreadCount != beforeSess.UnreadCount {
		t.Fatalf("連線不應改動已讀狀態: before=%+v after=%+v", beforeSess, sessAfterConnect)
	}

	// hub 訂閱與顯式 queue action 仍可用
	quiet.send(t, map[string]any{"type": "queue_remove", "id": q1.ID})
	quiet.await(t, "quiet 收到 queue_remove 更新", func(m map[string]any) bool {
		if m["type"] != "queue_update" {
			return false
		}
		q, _ := m["queue"].([]any)
		return len(q) == 1
	})

	quiet.send(t, map[string]any{"type": "queue_run_now", "id": q2.ID})
	quiet.await(t, "quiet 收到 queue_run_now user_message", func(m map[string]any) bool {
		return m["type"] == "user_message" && m["content"] == "顯式執行"
	})
	waitFor(t, "run_now 完成", func() bool {
		return !taskIsActive(s.ID) && queueLen(database, s.ID) == 0 && claudeMessages(database, s.ID) == 2
	})

	quiet.conn.Close()
	waitFor(t, "quiet owner 離線", func() bool { return liveConnCount(s.ID) == 1 })
	guest.barrier(t)
	if got := guest.count(presenceEvent("leave", ownerDisplayName)); got != 0 {
		t.Fatalf("live guest 不應收到背景 owner leave, got %d", got)
	}
}

func TestOwnerQuietWS_ParallelWithNormalOwner(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSession("quiet-parallel", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "owner sync", isType("sync"))

	_, ga := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "訪客甲", time.Hour)
	guest := dialClient(t, dial(s.ID, ga.Guest.Token))
	guest.await(t, "guest sync", isType("sync"))
	owner.await(t, "owner 收到 guest join", presenceEvent("join", "訪客甲"))

	quiet := dialClient(t, withWSQuery(dial(s.ID, ""), "sync_messages=0"))
	quiet.await(t, "quiet sync", isType("sync"))
	guest.barrier(t)

	if got := guest.count(presenceEvent("join", ownerDisplayName)); got != 0 {
		t.Fatalf("背景 owner 連線不應再廣播 owner join, got %d", got)
	}
	if got := strings.Join(presenceNames(s.ID), ","); got != ownerDisplayName+",訪客甲" {
		t.Fatalf("並行時在線名單錯誤: %s", got)
	}

	quiet.conn.Close()
	waitFor(t, "背景 owner 關閉", func() bool { return liveConnCount(s.ID) == 2 })
	guest.barrier(t)

	if got := guest.count(presenceEvent("leave", ownerDisplayName)); got != 0 {
		t.Fatalf("背景 owner 關閉不應廣播 owner leave, got %d", got)
	}
	if got := strings.Join(presenceNames(s.ID), ","); got != ownerDisplayName+",訪客甲" {
		t.Fatalf("背景 owner 關閉不應移除實體 owner: %s", got)
	}

	owner.conn.Close()
	leave := guest.await(t, "實體 owner 離線應廣播 leave", presenceEvent("leave", ownerDisplayName))
	if lo, _ := leave["online"].([]any); len(lo) != 1 || lo[0] != "訪客甲" {
		t.Fatalf("實體 owner 離線後名單錯誤: %v", leave["online"])
	}
}

func TestOwnerQuietWS_NormalOwnerStillEmitsPresence(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSession("normal-owner", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}

	_, ga := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "訪客甲", time.Hour)
	guest := dialClient(t, dial(s.ID, ga.Guest.Token))
	guest.await(t, "guest sync", isType("sync"))

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "owner sync", isType("sync"))

	join := guest.await(t, "guest 收到 normal owner join", presenceEvent("join", ownerDisplayName))
	if jo, _ := join["online"].([]any); len(jo) != 2 || jo[0] != ownerDisplayName || jo[1] != "訪客甲" {
		t.Fatalf("join 在線名單錯誤: %v", join["online"])
	}

	owner.conn.Close()
	leave := guest.await(t, "guest 收到 normal owner leave", presenceEvent("leave", ownerDisplayName))
	if lo, _ := leave["online"].([]any); len(lo) != 1 || lo[0] != "訪客甲" {
		t.Fatalf("leave 在線名單錯誤: %v", leave["online"])
	}
}

func TestOwnerQuietWS_GuestForgedSyncMessagesKeepsGuards(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSession("forged-guest", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	q, err := database.EnqueueMessage(s.ID, "保留佇列", "")
	if err != nil {
		t.Fatal(err)
	}

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "owner sync", isType("sync"))

	// 1) forged sync_messages=0 的 viewer 仍登記 presence、受 readOnly guard、可被 KickShare 踢線
	sh, ga := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "偽裝觀眾", time.Hour)
	guest := dialClient(t, withWSQuery(dial(s.ID, ga.Guest.Token), "sync_messages=0"))
	guest.await(t, "guest sync", isType("sync"))

	owner.await(t, "owner 收到 forged guest join", presenceEvent("join", "偽裝觀眾"))
	waitFor(t, "ShareOnline 應登記 forged guest", func() bool {
		return strings.Join(ShareOnline(sh.ID), ",") == "偽裝觀眾"
	})

	attacks := []map[string]any{
		{"type": "input", "data": "hijack"},
		{"type": "queue_remove", "id": q.ID},
		{"type": "queue_resume"},
		{"type": "queue_run_now", "id": q.ID},
	}
	for _, a := range attacks {
		guest.send(t, a)
	}
	guest.barrier(t)
	if got := guest.count(isType("error")); got != len(attacks) {
		t.Fatalf("forged viewer 指令應全部被拒絕, got %d want %d", got, len(attacks))
	}
	if queueLen(database, s.ID) != 1 || claudeMessages(database, s.ID) != 0 {
		t.Fatalf("forged viewer 不得改動佇列或觸發執行")
	}

	if err := database.RevokeShare(sh.ID); err != nil {
		t.Fatal(err)
	}
	KickShare(sh.ID)
	ended := guest.await(t, "forged guest 應收到 share_ended revoked", isType("share_ended"))
	if ended["content"] != shareEndRevoked {
		t.Fatalf("踢線原因錯誤: %v", ended["content"])
	}
	guest.waitClosed(t, 3*time.Second)
	owner.await(t, "owner 收到 forged guest leave", presenceEvent("leave", "偽裝觀眾"))

	// 2) forged sync_messages=0 的 guest 到期仍會被踢線
	_, ga2 := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "短命編輯", 2*time.Second)
	expiring := dialClient(t, withWSQuery(dial(s.ID, ga2.Guest.Token), "sync_messages=0"))
	expiring.await(t, "expiring guest sync", isType("sync"))
	ended2 := expiring.await(t, "forged guest 到期 share_ended", isType("share_ended"))
	if ended2["content"] != shareEndExpired {
		t.Fatalf("到期原因錯誤: %v", ended2["content"])
	}
	expiring.waitClosed(t, 3*time.Second)
}
