package db

import (
	"context"
	"errors"
	"testing"
)

func TestCodexPlanRejectsRoomAdmissionWithoutReceipts(t *testing.T) {
	d := roomTestDB(t)
	pm := roomSession(t, d, "Plan PM", "codex")
	worker := roomSession(t, d, "Plan worker", "codex")
	room, err := d.CreateRoom("合成工作室", []RoomMember{{SessionID: pm.ID, Role: RoomRolePM}, {SessionID: worker.ID, Role: RoomRoleWorker}})
	requireRoomTestOK(t, err)
	for _, id := range []string{pm.ID, worker.ID} {
		requireRoomTestOK(t, d.UpdateCodexMode(id, CodexModeQuestions))
	}
	for range 2 {
		if id, err := d.DispatchRoomJobWithTitle(room.ID, pm.ID, worker.ID, "合成任務", "測試派工"); id != 0 || !errors.Is(err, ErrCodexQuestionsSource) {
			t.Fatalf("job admitted: %d %v", id, err)
		}
		if err := d.AcceptRoomInput(room.ID, pm.ID, "room-fixture", "合成輸入", nil); !errors.Is(err, ErrCodexQuestionsSource) {
			t.Fatalf("room input admitted: %v", err)
		}
		if _, err := d.EnqueueAgentMessageCancelQuota(pm.ID, "合成聯絡", "", worker.ID, nil); !errors.Is(err, ErrCodexQuestionsSource) {
			t.Fatalf("MCP enqueue admitted: %v", err)
		}
	}
	requireRoomTestOK(t, d.DeliverRoomReports())
	var counts struct{ jobs, queue, receipts int }
	for _, item := range []struct {
		table string
		value *int
	}{{"room_jobs", &counts.jobs}, {"queued_messages", &counts.queue}, {"input_receipts", &counts.receipts}} {
		requireRoomTestOK(t, d.QueryRow("SELECT COUNT(*) FROM "+item.table).Scan(item.value))
		if *item.value != 0 {
			t.Fatalf("rejected source wrote %d rows to %s", *item.value, item.table)
		}
	}
	requireRoomTestOK(t, d.UpdateCodexMode(worker.ID, CodexModeExec))
	_, err = d.DispatchRoomJobWithTitle(room.ID, pm.ID, worker.ID, "一般任務", "一般執行")
	requireRoomTestOK(t, err)
	reply := bindQueuedRoomTestJob(t, d, worker.ID)
	requireRoomTestOK(t, d.FinishRoomJob(worker.ID, reply, "done"))
	requireRoomTestOK(t, d.DeliverRoomReports())
	items, err := d.ListQueuedMessages(pm.ID)
	requireRoomTestOK(t, err)
	if len(items) != 0 {
		t.Fatal("Plan PM received automated report")
	}
	planPM, err := d.GetSession(pm.ID)
	requireRoomTestOK(t, err)
	requireRoomTestOK(t, d.ChangeIdleCodexMode(context.Background(), planPM, CodexModeExec))
	for range 2 {
		requireRoomTestOK(t, d.DeliverRoomReports())
	}
	items, err = d.ListQueuedMessages(pm.ID)
	requireRoomTestOK(t, err)
	if len(items) != 1 || items[0].SourceSessionID != worker.ID {
		t.Fatalf("report was lost or repeated across the mode change: %v", items)
	}
	requireRoomTestOK(t, d.AcceptRoomInput(room.ID, pm.ID, "room-fixture", "一般輸入", nil))
}
