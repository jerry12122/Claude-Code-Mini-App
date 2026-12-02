package ws

import (
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestGuestSyncAndQueueUpdateHidePrivateAndRoomSources(t *testing.T) {
	database, dial := startShareServer(t)
	pm, err := database.CreateSession("pm", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	worker, err := database.CreateSession("worker", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(pm.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(pm.ID, "SECRET-PRIVATE-1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(pm.ID, "SECRET-ROOM-USER-1", db.RoomUserAuthorPrefix+"room-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessageFromCancelQuota(pm.ID, "SECRET-ROOM-REPORT-1", "room-report:room-1", worker.ID); err != nil {
		t.Fatal(err)
	}

	_, va := newShare(t, database, pm.ID, db.ShareRoleViewer, db.ShareModeLive, "觀眾", time.Hour)
	_, ea := newShare(t, database, pm.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯", time.Hour)

	viewer := dialClient(t, dial(pm.ID, va.Guest.Token))
	viewerSync := viewer.await(t, "viewer initial sync", isType("sync"))
	if q, _ := viewerSync["queue"].([]any); len(q) != 0 {
		t.Fatalf("viewer 初始 sync 不得收到任何佇列項目，got %v", viewerSync["queue"])
	}

	editor := dialClient(t, dial(pm.ID, ea.Guest.Token))
	editorSync := editor.await(t, "editor initial sync", isType("sync"))
	if eq, _ := editorSync["queue"].([]any); len(eq) != 0 {
		for _, raw := range eq {
			item, _ := raw.(map[string]any)
			content, _ := item["content"].(string)
			author, _ := item["author"].(string)
			src, _ := item["source_session_id"].(string)
			if strings.Contains(content, "SECRET-ROOM-") || strings.HasPrefix(author, "room-") || src != "" {
				t.Fatalf("editor 初始 sync 洩漏室來源佇列: %v", item)
			}
		}
	}

	owner := dialClient(t, withWSQuery(dial(pm.ID, ""), "sync_messages=0"))
	ownerSync := owner.await(t, "owner initial sync", isType("sync"))
	if oq, _ := ownerSync["queue"].([]any); len(oq) != 3 {
		t.Fatalf("owner 應收到全部 3 筆佇列，got %d", len(oq))
	}

	// 後續 push (BroadcastQueue) 也不可洩漏給 guest
	if _, err := database.EnqueueMessage(pm.ID, "SECRET-ROOM-USER-2", db.RoomUserAuthorPrefix+"room-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessageFromCancelQuota(pm.ID, "SECRET-ROOM-REPORT-2", "room-report:room-1", worker.ID); err != nil {
		t.Fatal(err)
	}
	BroadcastQueue(database, pm.ID)

	ownerUp := owner.await(t, "owner queue_update", func(m map[string]any) bool {
		q, _ := m["queue"].([]any)
		return m["type"] == "queue_update" && len(q) == 5
	})
	if oq, _ := ownerUp["queue"].([]any); len(oq) != 5 {
		t.Fatalf("owner queue_update 應為 5 筆，got %d", len(oq))
	}

	viewerUp := viewer.await(t, "viewer queue_update", isType("queue_update"))
	if vq, _ := viewerUp["queue"].([]any); len(vq) != 0 {
		t.Fatalf("viewer queue_update 不得洩漏私有或室來源佇列，got %v", viewerUp["queue"])
	}

	editorUp := editor.await(t, "editor queue_update", isType("queue_update"))
	if eq, _ := editorUp["queue"].([]any); len(eq) != 0 {
		for _, raw := range eq {
			item, _ := raw.(map[string]any)
			content, _ := item["content"].(string)
			author, _ := item["author"].(string)
			src, _ := item["source_session_id"].(string)
			if strings.Contains(content, "SECRET-ROOM-") || strings.HasPrefix(author, "room-") || src != "" {
				t.Fatalf("editor queue_update 洩漏室來源佇列: %v", item)
			}
		}
	}
}

func TestQueueSyncAuthAndNoDrain(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSession("qsync", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "claude", "舊訊", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.MarkSessionManualUnread(s.ID); err != nil {
		t.Fatal(err)
	}
	beforeSess, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(s.ID, "待同步項目", ""); err != nil {
		t.Fatal(err)
	}

	quiet := dialClient(t, withWSQuery(dial(s.ID, ""), "sync_messages=0"))
	quiet.await(t, "quiet sync", isType("sync"))

	quiet.send(t, map[string]any{"type": "queue_sync"})
	up := quiet.await(t, "owner queue_sync", isType("queue_update"))
	if q, _ := up["queue"].([]any); len(q) != 1 {
		t.Fatalf("owner queue_sync 應回傳 1 筆佇列，got %v", up["queue"])
	}
	afterSess, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if taskIsActive(s.ID) || claudeMessages(database, s.ID) != 1 || queueLen(database, s.ID) != 1 {
		t.Fatalf("queue_sync 不得 Drain 或觸發 agent: active=%v claude=%d queue=%d", taskIsActive(s.ID), claudeMessages(database, s.ID), queueLen(database, s.ID))
	}
	if afterSess.LastReadAt != beforeSess.LastReadAt || afterSess.ManualUnread != beforeSess.ManualUnread {
		t.Fatalf("queue_sync 不得改動已讀狀態: before=%+v after=%+v", beforeSess, afterSess)
	}
	if names := presenceNames(s.ID); len(names) != 0 {
		t.Fatalf("quiet owner queue_sync 不得登記 presence, got %v", names)
	}

	// viewer 與 editor 必須被拒且回標準 error
	_, va := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "觀眾", time.Hour)
	_, ea := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯", time.Hour)
	for _, tc := range []struct {
		name string
		tok  string
	}{
		{"viewer", va.Guest.Token},
		{"editor", ea.Guest.Token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := dialClient(t, dial(s.ID, tc.tok))
			c.await(t, tc.name+" sync", isType("sync"))
			beforeUp := c.count(isType("queue_update"))
			beforeErr := c.count(isType("error"))
			c.send(t, map[string]any{"type": "queue_sync"})
			c.barrier(t)
			if c.count(isType("error")) != beforeErr+1 {
				t.Fatalf("%s queue_sync 應回標準 error，got %d (before %d)", tc.name, c.count(isType("error")), beforeErr)
			}
			if c.count(isType("queue_update")) != beforeUp {
				t.Fatalf("%s queue_sync 不得回 queue_update", tc.name)
			}
		})
	}

	// room_wake 與 mcp_agent 必須被拒且回標準 error
	for _, local := range []string{"room_wake", "mcp_agent"} {
		t.Run(local, func(t *testing.T) {
			fDB, fURL := startFlaggedServer(t, local)
			fs, err := fDB.CreateSession("f-"+local, "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
			if err != nil {
				t.Fatal(err)
			}
			c := dialClient(t, fURL(fs.ID))
			c.await(t, local+" sync", isType("sync"))
			beforeUp := c.count(isType("queue_update"))
			beforeErr := c.count(isType("error"))
			c.send(t, map[string]any{"type": "queue_sync"})
			c.barrier(t)
			if c.count(isType("error")) != beforeErr+1 {
				t.Fatalf("%s queue_sync 應回標準 error，got %d (before %d)", local, c.count(isType("error")), beforeErr)
			}
			if c.count(isType("queue_update")) != beforeUp {
				t.Fatalf("%s queue_sync 不得回 queue_update", local)
			}
		})
	}
}

func TestBroadcastQueueSerializedWithDispatchLock(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSession("lock-order", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(s.ID, true); err != nil {
		t.Fatal(err)
	}
	owner := dialClient(t, withWSQuery(dial(s.ID, ""), "sync_messages=0"))
	owner.await(t, "owner sync", isType("sync"))

	dl := dispatchLock(s.ID)
	dl.Lock()
	if _, err := database.EnqueueMessage(s.ID, "first", db.RoomUserAuthorPrefix+"r1"); err != nil {
		dl.Unlock()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		BroadcastQueue(database, s.ID)
	}()
	// 持有 dispatchLock 期間，BroadcastQueue 必須阻塞等待，不得在鎖外先讀舊快照並插隊送出
	select {
	case <-done:
		dl.Unlock()
		t.Fatal("BroadcastQueue 未與 dispatchLock 互斥序列化")
	case <-time.After(40 * time.Millisecond):
	}
	// 在鎖內寫入較新狀態並先行廣播；隨後解鎖讓外部 BroadcastQueue 接續，其不得重放僅含 first 的舊快照
	if _, err := database.EnqueueMessage(s.ID, "second", db.RoomUserAuthorPrefix+"r1"); err != nil {
		dl.Unlock()
		t.Fatal(err)
	}
	msg, err := queueUpdate(database, s.ID)
	if err != nil {
		dl.Unlock()
		t.Fatal(err)
	}
	hub.Broadcast(s.ID, msg)
	dl.Unlock()
	<-done

	owner.barrier(t)
	owner.mu.Lock()
	defer owner.mu.Unlock()
	var updates []map[string]any
	for _, m := range owner.msgs {
		if m["type"] == "queue_update" {
			updates = append(updates, m)
		}
	}
	if len(updates) == 0 {
		t.Fatal("未收到 queue_update")
	}
	for i, u := range updates {
		q, _ := u["queue"].([]any)
		if len(q) < 2 {
			t.Fatalf("第 %d 則 queue_update 出現較舊快照（僅 %d 筆）: %v", i, len(q), u)
		}
	}
}
