package ws

import (
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestSyncAndQueueUpdateIncludeQueueDeliveryForOwnerOnly(t *testing.T) {
	database, dial := startShareServer(t)
	if _, err := database.PutGeneralSettings([]byte(`{"quotaGuardEnabled":true,"quotaGuardPercent":80,"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	s, err := database.CreateSession("delivery-ws", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(s.ID, "Q1", ""); err != nil {
		t.Fatal(err)
	}

	_, va := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "觀眾", time.Hour)
	_, ea := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯", time.Hour)

	owner := dialClient(t, withWSQuery(dial(s.ID, ""), "sync_messages=0"))
	ownerSync := owner.await(t, "owner sync", isType("sync"))
	if ownerSync["queue_delivery"] != db.QueueDeliveryBatch {
		t.Fatalf("owner 初始 sync 應帶 queue_delivery=batch，got %v", ownerSync["queue_delivery"])
	}

	viewer := dialClient(t, dial(s.ID, va.Guest.Token))
	viewerSync := viewer.await(t, "viewer sync", isType("sync"))
	if _, leaked := viewerSync["queue_delivery"]; leaked {
		t.Fatalf("viewer 初始 sync 不得洩漏 queue_delivery，got %v", viewerSync["queue_delivery"])
	}

	editor := dialClient(t, dial(s.ID, ea.Guest.Token))
	editorSync := editor.await(t, "editor sync", isType("sync"))
	if _, leaked := editorSync["queue_delivery"]; leaked {
		t.Fatalf("editor 初始 sync 不得洩漏 queue_delivery，got %v", editorSync["queue_delivery"])
	}

	if _, err := database.PutGeneralSettings([]byte(`{"quotaGuardEnabled":true,"quotaGuardPercent":80,"queueDelivery":"each"}`)); err != nil {
		t.Fatal(err)
	}
	BroadcastQueue(database, s.ID)

	ownerUp := owner.await(t, "owner queue_update", isType("queue_update"))
	if ownerUp["queue_delivery"] != db.QueueDeliveryEach {
		t.Fatalf("owner queue_update 應帶 queue_delivery=each，got %v", ownerUp["queue_delivery"])
	}
	editorUp := editor.await(t, "editor queue_update", isType("queue_update"))
	if _, leaked := editorUp["queue_delivery"]; leaked {
		t.Fatalf("editor queue_update 不得洩漏 queue_delivery，got %v", editorUp["queue_delivery"])
	}
}

func TestBroadcastQuotaResumeClearsKeepsQuotaResumeWhenModeOnlyChanges(t *testing.T) {
	database, dial := startShareServer(t)
	if _, err := database.PutGeneralSettings([]byte(`{"autoResumeOnQuota":true,"quotaGuardEnabled":true,"quotaGuardPercent":90,"queueDelivery":"each"}`)); err != nil {
		t.Fatal(err)
	}
	s, err := database.CreateSession("keep-resume", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(s.ID, "A", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if ok, err := database.TransitionQuotaResume(s.ID, db.QuotaResumeNone, db.QuotaResumeWaiting, "2026-11-18T10:01:00Z", false); err != nil || !ok {
		t.Fatalf("waiting ok=%v err=%v", ok, err)
	}
	_, _, genBefore, err := database.SnapshotQuotaResume(s.ID)
	if err != nil {
		t.Fatal(err)
	}

	owner := dialClient(t, withWSQuery(dial(s.ID, ""), "sync_messages=0"))
	_ = owner.await(t, "owner sync", isType("sync"))

	if _, err := database.PutGeneralSettings([]byte(`{"autoResumeOnQuota":true,"quotaGuardEnabled":true,"quotaGuardPercent":90,"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	if err := BroadcastQuotaResumeClears(database); err != nil {
		t.Fatal(err)
	}

	up := owner.await(t, "mode-only queue_update", isType("queue_update"))
	if up["queue_delivery"] != db.QueueDeliveryBatch {
		t.Fatalf("queue_delivery 應為 batch，got %v", up["queue_delivery"])
	}
	if up["quota_resume_state"] != db.QuotaResumeWaiting || up["quota_resume_at"] != "2026-11-18T10:01:00Z" || up["queue_paused"] != true {
		t.Fatalf("只改 mode 不得清 quota resume 或暫停狀態: %v", up)
	}
	stateAfter, atAfter, _, err := database.GetQuotaResume(s.ID)
	if err != nil || stateAfter != db.QuotaResumeWaiting || atAfter != "2026-11-18T10:01:00Z" {
		t.Fatalf("DB quota resume 被誤改: state=%s at=%s err=%v", stateAfter, atAfter, err)
	}
	if _, _, genAfter, err := database.SnapshotQuotaResume(s.ID); err != nil || genAfter != genBefore {
		t.Fatalf("DB quota resume gen 被誤改: gen=%d (before=%d) err=%v", genAfter, genBefore, err)
	}
}
