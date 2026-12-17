package db

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestQueueDeliveryPersistsAndRejectsIllegal(t *testing.T) {
	path := t.TempDir() + "/delivery.db"
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.GetGeneralSettings()
	if err != nil || got.QueueDelivery != QueueDeliveryBatch {
		t.Fatalf("缺設定應為一起送: %+v %v", got, err)
	}
	saved, err := d.PutGeneralSettings([]byte(`{"vscodeNoAdmin":true,"quotaGuardEnabled":true,"quotaGuardPercent":80,"queueDelivery":"batch"}`))
	if err != nil || saved.QueueDelivery != QueueDeliveryBatch || !saved.VscodeNoAdmin {
		t.Fatalf("應存一起送且保留其他欄: %+v %v", saved, err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	got, err = d.GetGeneralSettings()
	if err != nil || got.QueueDelivery != QueueDeliveryBatch || !got.VscodeNoAdmin {
		t.Fatalf("重開應保留: %+v %v", got, err)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"vscodeNoAdmin":true,"quotaGuardEnabled":true,"quotaGuardPercent":80,"queueDelivery":"all"}`)); !errors.Is(err, ErrInvalidQueueDelivery) {
		t.Fatalf("非法 enum 應拒絕: %v", err)
	}
	got, _ = d.GetGeneralSettings()
	if got.QueueDelivery != QueueDeliveryBatch {
		t.Fatalf("拒絕後不可改值: %+v", got)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"vscodeNoAdmin":false,"quotaGuardEnabled":true,"quotaGuardPercent":80}`)); err != nil {
		t.Fatal(err)
	}
	got, _ = d.GetGeneralSettings()
	if got.QueueDelivery != QueueDeliveryBatch || got.VscodeNoAdmin {
		t.Fatalf("缺欄不可把已存的一起送清掉: %+v", got)
	}
}

func TestIdleDeliverySnapshotsPrefixOnly(t *testing.T) {
	d, s := newFailureTestSession(t, t.TempDir()+"/idle.db")
	defer d.Close()
	if _, err := d.PutGeneralSettings([]byte(`{"quotaGuardEnabled":true,"quotaGuardPercent":80,"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"訊息1", "訊息2"} {
		if _, err := d.EnqueueMessage(s.ID, text, ""); err != nil {
			t.Fatal(err)
		}
	}
	q, _ := d.ListQueuedMessages(s.ID)
	head, err := d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.BatchID == "" || head.ID != q[0].ID {
		t.Fatalf("應只快照當下可送的前綴: %+v %v", head, err)
	}
	if _, err := d.EnqueueMessage(s.ID, "晚到", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(s.ID, "更晚", ""); err != nil {
		t.Fatal(err)
	}
	after, _ := d.ListQueuedMessages(s.ID)
	if len(after) != 4 || after[2].Content != "晚到" || after[2].BatchID != "" || after[3].BatchID != "" || after[0].BatchID != head.BatchID || after[1].BatchID != head.BatchID {
		t.Fatalf("晚到與快照外的第三筆不可入舊批: %+v", after)
	}
	solo, err := d.CreateSession("solo", "", "/tmp/s", "default", "codex", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(solo.ID, "只有一筆", ""); err != nil {
		t.Fatal(err)
	}
	head, err = d.ApplyIdleDelivery(context.Background(), solo.ID)
	if err != nil || head.BatchID != "" || head.Content != "只有一筆" {
		t.Fatalf("單筆應立即送出、不等第二筆: %+v %v", head, err)
	}
}

func TestIdleDeliveryMixedSourcesAndOverLimit(t *testing.T) {
	d, pm := newFailureTestSession(t, t.TempDir()+"/bound.db")
	defer d.Close()
	other, err := d.CreateSession("other", "", "/tmp/o", "default", "codex", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"quotaGuardEnabled":true,"quotaGuardPercent":80,"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(pm.ID, "私人", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.enqueueMessage(pm.ID, "別的來源", "", other.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(pm.ID, "工作回報", "room-job:9"); err != nil {
		t.Fatal(err)
	}
	head, err := d.ApplyIdleDelivery(context.Background(), pm.ID)
	if err != nil || head.BatchID == "" {
		t.Fatalf("不同來源應併成一批: %+v %v", head, err)
	}
	mixed, _ := d.ListQueuedMessages(pm.ID)
	if mixed[1].BatchID != head.BatchID || mixed[2].BatchID != "" {
		t.Fatalf("派工不可併批: %+v", mixed)
	}
	sent, err := d.PromoteQueuedBatch(context.Background(), pm.ID, head)
	if err != nil || len(sent) != 2 {
		t.Fatalf("混合批次應能寫入歷史: %d %v", len(sent), err)
	}
	// 互問 hop 要看整批：高 hop 那筆不在最後也算。人另外插話後只看新那一則。
	if got, err := d.LatestUserInput(pm.ID); err != nil || got != "私人\n別的來源" {
		t.Fatalf("最近一輪應含整批: %q %v", got, err)
	}
	if err := d.AddMessage(pm.ID, "user", "插話", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := d.LatestUserInput(pm.ID); err != nil || got != "插話" {
		t.Fatalf("插話後只看新訊息: %q %v", got, err)
	}
	if err := d.ClearQueuedMessages(pm.ID); err != nil {
		t.Fatal(err)
	}
	room, err := d.CreateRoom("這間", []RoomMember{{SessionID: pm.ID, Role: RoomRolePM}})
	if err != nil {
		t.Fatal(err)
	}
	author := RoomUserAuthorPrefix + room.ID
	if _, err := d.EnqueueMessage(pm.ID, "室1", author); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(pm.ID, "室2", author); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(pm.ID, "別間", RoomUserAuthorPrefix+"other"); err != nil {
		t.Fatal(err)
	}
	head, err = d.ApplyIdleDelivery(context.Background(), pm.ID)
	if err != nil || head.BatchID == "" {
		t.Fatal(err)
	}
	rows, _ := d.ListQueuedMessages(pm.ID)
	if rows[0].BatchID == "" || rows[1].BatchID != rows[0].BatchID || rows[2].BatchID != rows[0].BatchID {
		t.Fatalf("不同 room 也應併入: %+v", rows)
	}
	if err := d.ClearQueuedMessages(pm.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateRoom(room.ID, nil, &[]RoomMember{{SessionID: other.ID, Role: RoomRolePM}}, pm.ID); err != nil {
		t.Fatal(err)
	}
	fresh, err := d.CreateSession("fresh", "", "/tmp/n", "default", "codex", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(fresh.ID, "a", author); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(fresh.ID, "b", author); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ApplyIdleDelivery(context.Background(), fresh.ID); !errors.Is(err, ErrRoomPMChanged) && !errors.Is(err, ErrQueueBatchConflict) {
		t.Fatalf("交接後不可用舊 PM 送出: %v", err)
	}
	left, _ := d.ListQueuedMessages(fresh.ID)
	if len(left) != 2 || left[0].BatchID != "" || left[1].BatchID != "" {
		t.Fatalf("交接失敗不可消耗: %+v", left)
	}
	if err := d.ClearQueuedMessages(pm.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 101; i++ {
		if _, err := d.EnqueueMessage(pm.ID, "x", ""); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := d.ListQueuedMessages(pm.ID)
	if _, err := d.ApplyIdleDelivery(context.Background(), pm.ID); !errors.Is(err, ErrQueueBatchInvalid) {
		t.Fatalf("超過 100 應拒絕而不是截斷: %v", err)
	}
	after, _ := d.ListQueuedMessages(pm.ID)
	if len(after) != len(before) || after[0].BatchID != "" {
		t.Fatal("超限不可消耗")
	}
}

func TestIdleDeliveryEachKeepsFIFOAndCancel(t *testing.T) {
	d, s := newFailureTestSession(t, t.TempDir()+"/each.db")
	defer d.Close()
	if _, err := d.PutGeneralSettings([]byte(`{"queueDelivery":"each"}`)); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"先", "後"} {
		if _, err := d.EnqueueMessage(s.ID, text, ""); err != nil {
			t.Fatal(err)
		}
	}
	head, err := d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.Content != "先" || head.BatchID != "" {
		t.Fatalf("逐筆應維持 FIFO: %+v %v", head, err)
	}
	rows, _ := d.ListQueuedMessages(s.ID)
	if rows[0].BatchID != "" || rows[1].BatchID != "" {
		t.Fatal("逐筆不可寫批次")
	}
	if _, err := d.PutGeneralSettings([]byte(`{"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	head, err = d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.BatchID == "" {
		t.Fatal(err)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"queueDelivery":"each"}`)); err != nil {
		t.Fatal(err)
	}
	again, err := d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || again.BatchID != head.BatchID {
		t.Fatalf("切回逐筆不可拆開既有快照: %+v %v", again, err)
	}
	if err := d.CancelQueueBatch(context.Background(), "", s.ID, head.BatchID); err != nil {
		t.Fatal(err)
	}
	left, _ := d.ListQueuedMessages(s.ID)
	if len(left) != 2 || left[0].Content != "先" || left[0].BatchID != "" || left[1].BatchID != "" {
		t.Fatalf("取消應留下原文且解除批次: %+v", left)
	}
	huge := strings.Repeat("x", (8<<20)+1)
	solo, err := d.CreateSession("size", "", "/tmp/size", "default", "codex", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := d.EnqueueMessage(solo.ID, huge, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.ApplyIdleDelivery(context.Background(), solo.ID); !errors.Is(err, ErrQueueBatchInvalid) {
		t.Fatalf("超過 16MiB 應拒絕: %v", err)
	}
	kept, _ := d.ListQueuedMessages(solo.ID)
	if len(kept) != 2 || kept[0].BatchID != "" || kept[1].Content != huge {
		t.Fatal("超限不可截斷或消耗")
	}
}

func TestMixedBatchSurvivesRoomChanges(t *testing.T) {
	d := roomTestDB(t)
	old := roomSession(t, d, "old", "claude")
	next := roomSession(t, d, "next", "codex")
	room, err := d.CreateRoom("mixed", []RoomMember{{SessionID: old.ID, Role: RoomRolePM}, {SessionID: next.ID, Role: RoomRoleWorker}})
	if err != nil {
		t.Fatal(err)
	}
	requireRoomTestOK(t, d.AcceptRoomInput(room.ID, old.ID, "one", "室內", nil))
	if _, err := d.EnqueueMessage(old.ID, "私人", ""); err != nil {
		t.Fatal(err)
	}
	q, _ := d.ListQueuedMessages(old.ID)
	if _, err := d.ScheduleQueueBatch(context.Background(), "", old.ID, "mixed", batchItems(q)); err != nil {
		t.Fatal(err)
	}
	members := []RoomMember{{SessionID: old.ID, Role: RoomRoleWorker}, {SessionID: next.ID, Role: RoomRolePM}}
	if err := d.UpdateRoom(room.ID, nil, &members, old.ID); !errors.Is(err, ErrRoomHandoffBusy) {
		t.Fatalf("混合批次含本室項目時不可交接拆批: %v", err)
	}
	requireRoomTestOK(t, d.DeleteRoom(room.ID))
	left, _ := d.ListQueuedMessages(old.ID)
	if len(left) != 1 || left[0].BatchID != "" {
		t.Fatalf("刪除工作室應解組並保留其他訊息: %+v", left)
	}
}

func TestQuotaResumeRequeuesWholeBatch(t *testing.T) {
	d, s := newFailureTestSession(t, t.TempDir()+"/requeue.db")
	defer d.Close()
	other, err := d.CreateSession("other", "", "/tmp/o", "default", "codex", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"autoResumeOnQuota":true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.enqueueMessage(s.ID, "甲", "", other.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(s.ID, "乙", ""); err != nil {
		t.Fatal(err)
	}
	head, err := d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := d.PromoteQueuedBatch(context.Background(), s.ID, head)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(s.ID, "晚到", ""); err != nil {
		t.Fatal(err)
	}
	ok, err := d.ArmQuotaResume(s.ID, sent[1].ID, QuotaResumeNone, QuotaResumeWaiting, "2026-12-03T10:00:00Z", 0)
	if err != nil || !ok {
		t.Fatalf("arm: %v %v", ok, err)
	}
	head, err = d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.BatchID == "" || head.Content != "甲" || head.SourceSessionID != other.ID {
		t.Fatalf("整批應回到佇列最前: %+v %v", head, err)
	}
	again, err := d.PromoteQueuedBatch(context.Background(), s.ID, head)
	if err != nil || len(again) != 2 || again[1].Content != "乙" {
		t.Fatalf("重跑應含整批: %d %v", len(again), err)
	}
	if left, _ := d.ListQueuedMessages(s.ID); len(left) != 1 || left[0].Content != "晚到" {
		t.Fatalf("晚到的訊息不併入: %+v", left)
	}
}

func TestIdleDeliveryAbsorbsLaterItemsIntoHeadBatch(t *testing.T) {
	d, s := newFailureTestSession(t, t.TempDir()+"/absorb.db")
	defer d.Close()
	if _, err := d.PutGeneralSettings([]byte(`{"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"一", "二"} {
		if _, err := d.EnqueueMessage(s.ID, text, ""); err != nil {
			t.Fatal(err)
		}
	}
	q, _ := d.ListQueuedMessages(s.ID)
	manual, err := d.ScheduleQueueBatch(context.Background(), "", s.ID, "manual", batchItems(q))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"三", "四"} {
		if _, err := d.EnqueueMessage(s.ID, text, ""); err != nil {
			t.Fatal(err)
		}
	}
	head, err := d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.BatchID == "" || head.BatchID == manual || head.Content != "一" {
		t.Fatalf("手動批次應在取出時吸收後面的新訊息: %+v %v", head, err)
	}
	rows, _ := d.ListQueuedMessages(s.ID)
	if len(rows) != 4 {
		t.Fatalf("不可消耗任何訊息: %+v", rows)
	}
	for _, r := range rows {
		if r.BatchID != head.BatchID {
			t.Fatalf("四則都應在同一批: %+v", rows)
		}
	}
	if pending, _ := d.QueueBatchPending(s.ID, manual); pending {
		t.Fatal("舊批次應改為已取消")
	}
	sent, err := d.PromoteQueuedBatch(context.Background(), s.ID, head)
	if err != nil || len(sent) != 4 || sent[3].Content != "四" {
		t.Fatalf("整批四則應一起送出: %d %v", len(sent), err)
	}
}

func TestIdleDeliveryHeadBatchStaysWhenEachOrNothingNew(t *testing.T) {
	d, s := newFailureTestSession(t, t.TempDir()+"/keep.db")
	defer d.Close()
	for _, text := range []string{"一", "二"} {
		if _, err := d.EnqueueMessage(s.ID, text, ""); err != nil {
			t.Fatal(err)
		}
	}
	q, _ := d.ListQueuedMessages(s.ID)
	manual, err := d.ScheduleQueueBatch(context.Background(), "", s.ID, "manual", batchItems(q))
	if err != nil {
		t.Fatal(err)
	}
	head, err := d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.BatchID != manual {
		t.Fatalf("沒有新訊息時維持原批次: %+v %v", head, err)
	}
	if _, err := d.PutGeneralSettings([]byte(`{"queueDelivery":"each"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(s.ID, "三", ""); err != nil {
		t.Fatal(err)
	}
	head, err = d.ApplyIdleDelivery(context.Background(), s.ID)
	if err != nil || head.BatchID != manual {
		t.Fatalf("逐筆模式不可改動手動批次: %+v %v", head, err)
	}
	if rows, _ := d.ListQueuedMessages(s.ID); rows[2].BatchID != "" {
		t.Fatalf("逐筆模式新訊息不入批: %+v", rows)
	}
}
