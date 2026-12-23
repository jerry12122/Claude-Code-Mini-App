package ws

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/media"
)

func TestSteerDeliversDuringClaudeTurn(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	syncMsg := client.await(t, "sync", isType("sync"))
	if supported, _ := syncMsg["steer_supported"].(bool); !supported {
		t.Fatalf("claude sync 應宣告可插話: %v", syncMsg["steer_supported"])
	}
	client.send(t, map[string]any{"type": "input", "data": "blocksteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "改做 B", "request_id": "steer-1"})
	client.await(t, "steer accepted", func(m map[string]any) bool {
		return m["type"] == "input_accepted" && m["request_id"] == "steer-1"
	})
	client.await(t, "steer user message", func(m map[string]any) bool {
		return m["type"] == "user_message" && m["kind"] == "steer" && m["content"] == "改做 B"
	})
	waitFor(t, "steer applied", func() bool {
		return !taskIsActive(s.ID) && lastReply(database, s.ID) == "steer:改做 B"
	})
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var sawSteer bool
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == "改做 B" {
			sawSteer = true
		}
	}
	if !sawSteer {
		t.Fatal("插話沒寫進歷史")
	}
	assertSteerHistoryOrder(t, msgs, "working", "改做 B", "steer:改做 B")
}

func assertSteerHistoryOrder(t *testing.T, msgs []*db.Message, before, steer, after string) {
	t.Helper()
	var seq []string
	for _, m := range msgs {
		switch {
		case m.Role == "claude" && (m.Content == before || m.Content == after):
			seq = append(seq, m.Content)
		case m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == steer:
			seq = append(seq, m.Content)
		}
	}
	if len(seq) != 3 || seq[0] != before || seq[1] != steer || seq[2] != after {
		t.Fatalf("歷史順序應為前段回覆、插話、後段回覆，got %v", seq)
	}
}

func TestSteerFallsBackToQueueWhenUnsupported(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("q", "", t.TempDir(), "default", "fakeq", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "block-1"})
	waitFor(t, "block running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "should-queue", "request_id": "steer-q"})
	client.await(t, "queued route", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["value"] == "queue"
	})
	waitFor(t, "queued", func() bool { return queueLen(database, s.ID) == 1 })
	fakeGate <- nil
	waitFor(t, "drained", func() bool {
		return queueLen(database, s.ID) == 0 && !taskIsActive(s.ID)
	})
}

func TestSteerNotRecappedOnNextTurn(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "blocksteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "改做 B", "request_id": "steer-2"})
	waitFor(t, "first turn done", func() bool { return !taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "input", "data": "下一輪"})
	waitFor(t, "next prompt without recap", func() bool {
		return lastReply(database, s.ID) == "ok:下一輪"
	})
}

func TestSteerQueuesAfterStdinClosed(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "lingersteer 先做 A"})
	waitFor(t, "turn lingering", func() bool {
		return taskIsActive(s.ID) && lookupSteerInbox(s.ID) == nil
	})
	client.send(t, map[string]any{"type": "steer", "data": "太晚了", "request_id": "steer-late"})
	client.await(t, "queued after stdin closed", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["value"] == "queue"
	})
	waitFor(t, "queued", func() bool { return queueLen(database, s.ID) == 1 })
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == "太晚了" {
			t.Fatal("stdin 已關仍寫進插話歷史")
		}
	}
	waitFor(t, "linger ended", func() bool { return !taskIsActive(s.ID) })
}

func TestSteerWriteFailureLeavesNoHistory(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "failsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "沒寫進去", "request_id": "steer-fail"})
	client.await(t, "queued after write failure", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["value"] == "queue"
	})
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer {
			t.Fatalf("寫入失敗仍留下插話列: %+v", m)
		}
	}
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "failsteer ended", func() bool { return !taskIsActive(s.ID) })
}

func TestSteerWriteFailureKeepsAttachmentsForQueue(t *testing.T) {
	database, wsURL := startTestServer(t)
	old := media.WorkspaceDir
	media.WorkspaceDir = t.TempDir()
	t.Cleanup(func() { media.WorkspaceDir = old })
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	p, err := media.SaveUpload(s.ID, "note.txt", strings.NewReader("note"))
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddAttachment(&db.Attachment{ID: "steer-file", SessionID: s.ID, Name: "note.txt", StorageName: filepath.Base(p), MimeType: "text/plain", Size: 4}); err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "failsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "沒寫進去", "request_id": "steer-fail-file", "attachment_ids": []string{"steer-file"}})
	client.await(t, "queued after write failure", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["value"] == "queue"
	})
	// steer_result 比 Dispatch 先送出，慢的時候佇列還沒寫入。
	waitFor(t, "queued with attachment", func() bool { return queueLen(database, s.ID) == 1 })
	if _, err := database.GetAttachment(s.ID, "steer-file"); err != nil {
		t.Fatalf("寫入失敗後附件被刪: %v", err)
	}
	queue, err := database.ListQueuedMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(queue) != 1 || len(queue[0].AttachmentIDs) != 1 || queue[0].AttachmentIDs[0] != "steer-file" {
		t.Fatalf("排隊應保留附件: %+v", queue)
	}
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer {
			t.Fatalf("寫入失敗仍留下插話列: %+v", m)
		}
	}
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "failsteer ended", func() bool { return !taskIsActive(s.ID) })
}

func TestSteerCancelDoesNotHoldDispatch(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "holdsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "取消中", "request_id": "steer-cancel"})
	if _, err := database.EnqueueMessage(s.ID, "下一則不該自動跑", ""); err != nil {
		t.Fatal(err)
	}
	// 同一條連線在插話等待時也要能立刻停止。
	client.send(t, map[string]any{"type": "interrupt"})
	client.await(t, "steer released after cancel", func(m map[string]any) bool {
		return (m["type"] == "steer_result" && m["request_id"] == "steer-cancel") ||
			(m["type"] == "input_accepted" && m["request_id"] == "steer-cancel")
	})
	waitFor(t, "holdsteer ended", func() bool { return !taskIsActive(s.ID) })
	paused, err := database.QueuePaused(s.ID)
	if err != nil || !paused {
		t.Fatalf("停止後佇列應暫停: paused=%v err=%v", paused, err)
	}
	if taskIsActive(s.ID) {
		t.Fatal("停止後不該自動開始下一則")
	}
	if queueLen(database, s.ID) == 0 {
		t.Fatal("暫停的佇列不該被吃掉")
	}
}
