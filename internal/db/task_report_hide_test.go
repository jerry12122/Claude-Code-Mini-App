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
