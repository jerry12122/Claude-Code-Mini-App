package ws

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestAppendAutoAllowKeepsBodySeparateAndSplitsParagraphs(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/auto-turn.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("p", "", "/tmp/p", "bypassPermissions", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	msgID, err := database.CreatePendingMessage(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AppendMessageContent(msgID, "先看狀態"); err != nil {
		t.Fatal(err)
	}

	var sent []serverMsg
	unsub := hub.Subscribe(s.ID, func(msg serverMsg) bool {
		sent = append(sent, msg)
		return true
	})
	defer unsub()
	turn := &runTurn{
		h:     &wsConn{database: database, sessionID: s.ID},
		msgID: msgID,
	}
	turn.content = &messageBuffer{
		write: func(text string) error { return database.AppendMessageContent(msgID, text) },
		send:  func(msg serverMsg) { sent = append(sent, msg) },
	}
	turn.appendAutoAllow("Bash", "", "set -e\ncd /tmp")
	if err := database.AppendMessageContent(msgID, "接著改檔"); err != nil {
		t.Fatal(err)
	}

	got, err := database.MessageByID(s.ID, msgID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Content, "已自動允許") || strings.Contains(got.Content, "set -e") {
		t.Fatalf("正文不應含自動允許指令: %q", got.Content)
	}
	if !strings.Contains(got.Content, "先看狀態\n\n接著改檔") {
		t.Fatalf("提示拿掉後前後文字仍須分段: %q", got.Content)
	}
	if len(got.AutoAllows) != 1 || got.AutoAllows[0].Content != "set -e\ncd /tmp" {
		t.Fatalf("紀錄=%+v", got.AutoAllows)
	}
	var sawAllow, sawStreaming bool
	for _, msg := range sent {
		if msg.Type == "auto_allow" && msg.ID == msgID && msg.AutoAllow != nil && msg.AutoAllowCount == 1 && len(msg.AutoAllows) == 0 {
			sawAllow = true
		}
		if msg.Type == "status" && msg.Value == StateStreaming {
			sawStreaming = true
		}
	}
	if !sawAllow {
		t.Fatalf("應廣播 auto_allow: %+v", sent)
	}
	if sawStreaming {
		t.Fatal("自動允許紀錄不可把狀態切成 STREAMING")
	}

	turn.appendAutoAllow("Bash", "", "echo second")
	var second *serverMsg
	for i := range sent {
		if sent[i].Type == "auto_allow" && sent[i].AutoAllowCount == 2 {
			second = &sent[i]
		}
	}
	if second == nil || second.AutoAllow == nil || second.AutoAllow.Content != "echo second" || len(second.AutoAllows) != 0 {
		t.Fatalf("第二次只應送新的那一筆: %+v", sent)
	}
}

func TestAppendAutoAllowFollowsCurrentMessageAfterSteerSplit(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/auto-steer.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("p", "", "/tmp/p", "bypassPermissions", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	first, err := database.CreatePendingMessage(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn := &runTurn{
		h:     &wsConn{database: database, sessionID: s.ID},
		msgID: first,
	}
	turn.content = &messageBuffer{
		write: func(text string) error { return database.AppendMessageContent(turn.msgID, text) },
		send:  func(serverMsg) {},
	}
	turn.appendAutoAllow("Bash", "", "echo first")

	if err := database.FinalizeMessage(first); err != nil {
		t.Fatal(err)
	}
	second, err := database.CreatePendingMessage(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn.msgID = second
	turn.content = &messageBuffer{
		write: func(text string) error { return database.AppendMessageContent(turn.msgID, text) },
		send:  func(serverMsg) {},
	}
	turn.appendAutoAllow("Bash", "", "echo second")

	a, err := database.MessageByID(s.ID, first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := database.MessageByID(s.ID, second)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.AutoAllows) != 1 || a.AutoAllows[0].Content != "echo first" {
		t.Fatalf("第一則=%+v", a.AutoAllows)
	}
	if len(b.AutoAllows) != 1 || b.AutoAllows[0].Content != "echo second" {
		t.Fatalf("第二則=%+v", b.AutoAllows)
	}
}

func TestRedactGuestAutoAllows(t *testing.T) {
	long := strings.Repeat("z", 250)
	rec := db.AutoAllow{Tool: "Bash", Content: long}
	msg := redactGuestAutoAllows(serverMsg{
		Type:           "auto_allow",
		AutoAllow:      &rec,
		AutoAllowCount: 1,
	})
	if msg.AutoAllow == nil || msg.AutoAllow.Content != strings.Repeat("z", 200) {
		t.Fatalf("即時事件也要截斷: %+v", msg.AutoAllow)
	}
	raw, err := json.Marshal([]syncMsgRow{{ID: 1, AutoAllows: []db.AutoAllow{{Content: long}}}})
	if err != nil {
		t.Fatal(err)
	}
	sync := redactGuestAutoAllows(serverMsg{Type: "sync", Messages: raw})
	var rows []syncMsgRow
	if err := json.Unmarshal(sync.Messages, &rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].AutoAllows[0].Content != strings.Repeat("z", 200) {
		t.Fatalf("sync 也要截斷: %q", rows[0].AutoAllows[0].Content)
	}
}

func TestDeleteEmptyMessageKeepsAutoAllowOnlyReply(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/auto-empty.db")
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
	turn := &runTurn{h: &wsConn{database: database, sessionID: s.ID}, msgID: id}
	turn.appendAutoAllow("Bash", "", "true")
	if err := database.DeleteEmptyMessage(id); err != nil {
		t.Fatal(err)
	}
	got, err := database.MessageByID(s.ID, id)
	if err != nil || len(got.AutoAllows) != 1 {
		t.Fatalf("中止後只有自動允許的回覆應留下: %+v %v", got, err)
	}
}
