package db

import "testing"

func TestHideTaskReportsKeepsLimitAndHasMoreWindow(t *testing.T) {
	database := roomTestDB(t)
	s, err := database.CreateSession("pm", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddUserMessageWithAttachments(s.ID, "先問", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "claude", "先答", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddTaskReportMessage(s.ID, "任務結果：舊結論", TaskReportAuthorPref+"room-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "claude", "看過結果", ""); err != nil {
		t.Fatal(err)
	}

	all, err := database.ListMessages(s.ID)
	if err != nil || len(all) != 4 {
		t.Fatalf("完整歷史應含回報: %d %v", len(all), err)
	}
	hidden, err := database.ListMessagesQuery(MessageQuery{SessionID: s.ID, IncludeResult: true, HideTaskReports: true, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(hidden) != 2 || hidden[0].Content != "先答" || hidden[1].Content != "看過結果" {
		t.Fatalf("隱藏後 limit 應只算可見列: %+v", hidden)
	}
	recent, err := database.RecentConversation(s.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range recent {
		if m.Content == "任務結果：舊結論" {
			found = true
		}
	}
	if !found {
		t.Fatalf("接手摘錄應保留回報: %+v", recent)
	}
}

func TestVisibleQueuedMessagesHidesTaskReports(t *testing.T) {
	items := []QueuedMessage{
		{ID: 1, Content: "使用者", Author: ""},
		{ID: 2, Content: "任務結果：甲", Author: TaskReportAuthorPref + "room-1"},
	}
	got := VisibleQueuedMessages(items)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("可見佇列=%+v", got)
	}
	if !QueueHasTaskReports(items) {
		t.Fatal("應偵測到隱藏回報")
	}
}

func TestMarkTaskReportsSkipsStaleRows(t *testing.T) {
	database := roomTestDB(t)
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, RoomModeTasks, `{}`); err != nil {
		t.Fatal(err)
	}
	keep, err := database.CreateTask(Task{RoomID: room.ID, Title: "甲", Phase: "active", CreatedBy: TaskCreatedByUser})
	if err != nil {
		t.Fatal(err)
	}
	stale, err := database.CreateTask(Task{RoomID: room.ID, Title: "乙", Phase: "active", CreatedBy: TaskCreatedByUser})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SaveTaskResult(keep.ID, "結論甲"); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveTaskResult(stale.ID, "結論乙"); err != nil {
		t.Fatal(err)
	}
	keep, _ = database.GetTask(keep.ID)
	stale, _ = database.GetTask(stale.ID)
	if err := database.SaveTaskResult(stale.ID, "結論乙改過"); err != nil {
		t.Fatal(err)
	}
	if err := database.MarkTaskReports(room.ID, []TaskReportStamp{
		{ID: keep.ID, Revision: keep.Revision, ResultAt: keep.ResultAt},
		{ID: stale.ID, Revision: stale.Revision, ResultAt: stale.ResultAt},
	}); err != nil {
		t.Fatal(err)
	}
	gotKeep, _ := database.GetTask(keep.ID)
	gotStale, _ := database.GetTask(stale.ID)
	if !gotKeep.Reported {
		t.Fatal("沒改過的列應標成已回報")
	}
	if gotStale.Reported {
		t.Fatal("對不上的列應略過，保持未回報")
	}
}

func TestAcceptInputUnpausesWhenOnlyTaskReportsQueued(t *testing.T) {
	database := roomTestDB(t)
	s, err := database.CreateSession("pm", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO queued_messages (session_id, content, attachment_ids, author, source_session_id) VALUES (?, ?, '[]', ?, '')`,
		s.ID, "任務結果：甲", TaskReportAuthorPref+"room-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.AcceptInput(s.ID, "owner", "u1", "請繼續", "", nil); err != nil {
		t.Fatal(err)
	}
	paused, err := database.QueuePaused(s.ID)
	if err != nil || paused {
		t.Fatalf("只剩任務回報時使用者送出應解除暫停: paused=%v err=%v", paused, err)
	}
	if _, err := database.EnqueueAgentMessageCancelQuota(s.ID, "代理補充", "", "", nil); err != nil {
		t.Fatal(err)
	}
}
