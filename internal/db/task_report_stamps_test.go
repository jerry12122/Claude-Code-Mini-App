package db

import (
	"context"
	"testing"
)

func TestPromoteQueuedBatchKeepsTaskReportStamps(t *testing.T) {
	database, err := Open(t.TempDir() + "/stamps.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	session, err := database.CreateSession("pm", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO queued_messages (session_id, content, attachment_ids, author, source_session_id, report_stamps) VALUES (?, ?, '[]', ?, '', ?)`,
		session.ID, "任務結果：甲", TaskReportAuthorPref+"room-a", `[{"ID":"task-a","Revision":1,"ResultAt":"t1"}]`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO queued_messages (session_id, content, attachment_ids, author, source_session_id) VALUES (?, ?, '[]', '', '')`,
		session.ID, "使用者補充"); err != nil {
		t.Fatal(err)
	}
	items, err := database.ListQueuedMessages(session.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("queue=%v err=%v", items, err)
	}
	if _, err := database.PutGeneralSettings([]byte(`{"queueDelivery":"batch"}`)); err != nil {
		t.Fatal(err)
	}
	head, err := database.ApplyIdleDelivery(context.Background(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if head.BatchID == "" {
		t.Fatal("預設應併成一批")
	}
	msgs, err := database.PromoteQueuedBatch(context.Background(), session.ID, head)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("batch messages=%d", len(msgs))
	}
	stamps, err := database.MessageReportStamps(session.ID, msgs[len(msgs)-1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stamps) != 1 || stamps[0].ID != "task-a" {
		t.Fatalf("合併後最後一則應帶著回報紀錄: %+v", stamps)
	}
	// 前面各列若也帶紀錄，收尾會當成沒讀到的插話而重送。
	rows, err := database.ListMessageReportStamps(session.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("只有最後一則該帶回報紀錄: %+v err=%v", rows, err)
	}
}
