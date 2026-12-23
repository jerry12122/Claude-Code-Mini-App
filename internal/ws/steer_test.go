package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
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
