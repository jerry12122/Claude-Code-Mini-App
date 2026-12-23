package db

import (
	"strings"
	"testing"
)

func TestAppendMessageAutoAllowAndKeepNonEmpty(t *testing.T) {
	database, err := Open(t.TempDir() + "/auto.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("p", "", "/tmp/p", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	id, err := database.CreatePendingMessage(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := database.AppendMessageAutoAllow(id, AutoAllow{Tool: "Bash", Content: "echo hi", At: "2026-12-23 00:00:00"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Tool != "Bash" || items[0].Content != "echo hi" {
		t.Fatalf("items=%+v", items)
	}
	if err := database.DeleteEmptyMessage(id); err != nil {
		t.Fatal(err)
	}
	got, err := database.MessageByID(s.ID, id)
	if err != nil {
		t.Fatal("只有自動允許的空正文訊息不可刪掉")
	}
	if len(got.AutoAllows) != 1 || got.Content != "" {
		t.Fatalf("got=%+v", got)
	}

	emptyID, err := database.CreatePendingMessage(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.DeleteEmptyMessage(emptyID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.MessageByID(s.ID, emptyID); err == nil {
		t.Fatal("真正空白的訊息仍應刪除")
	}
}

func TestListMessagesQueryIncludesAutoAllows(t *testing.T) {
	database, err := Open(t.TempDir() + "/auto-list.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("p", "", "/tmp/p", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	id, err := database.CreatePendingMessage(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.AppendMessageAutoAllow(id, AutoAllow{Tool: "Edit", Content: "{\n  \"file_path\": \"a.go\"\n}", At: "t"}); err != nil {
		t.Fatal(err)
	}
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || len(msgs[0].AutoAllows) != 1 || msgs[0].AutoAllows[0].Tool != "Edit" {
		t.Fatalf("msgs=%+v", msgs)
	}
}

func TestTruncateAutoAllowsForGuest(t *testing.T) {
	long := strings.Repeat("x", 250)
	got := TruncateAutoAllowsForGuest([]AutoAllow{{Tool: "Bash", Content: long, At: "t"}})
	if len(got) != 1 || got[0].Content != strings.Repeat("x", 200) {
		t.Fatalf("訪客內容應截到 200 字: %q", got[0].Content)
	}
	msgs := []*Message{{AutoAllows: []AutoAllow{{Content: long}}}}
	TruncateMessagesAutoAllowsForGuest(msgs)
	if msgs[0].AutoAllows[0].Content != strings.Repeat("x", 200) {
		t.Fatal("訊息列也應截斷")
	}
}

func TestTruncateAutoAllowStore(t *testing.T) {
	ok := strings.Repeat("字", 20000)
	if TruncateAutoAllowStore(ok) != ok {
		t.Fatal("剛好上限不應截斷")
	}
	got := TruncateAutoAllowStore(ok + "尾")
	if !strings.HasPrefix(got, ok) || !strings.Contains(got, "已截斷") {
		t.Fatalf("超過上限應截斷並寫明: %q", got[len(got)-40:])
	}
}
