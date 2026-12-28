package ws

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/codex"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// sideSpy 記下側問收到的參數；一般回合照常交給 fakeRunner。
type sideSpy struct {
	fakeRunner
	mu       sync.Mutex
	opts     []agent.RunOptions
	turnIDs  []string // 一般回合收到的 agent 對話 ID
	canceled chan string
}

func (*sideSpy) SupportsSide() bool { return true }

func (r *sideSpy) Run(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) error {
	r.mu.Lock()
	if !opts.Side {
		r.turnIDs = append(r.turnIDs, opts.SessionID)
		r.mu.Unlock()
		return r.fakeRunner.Run(ctx, opts, cb)
	}
	r.opts = append(r.opts, opts)
	r.mu.Unlock()
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: "forked"})
	if strings.Contains(opts.Prompt, "hang") {
		<-ctx.Done()
		r.canceled <- opts.Prompt
		return ctx.Err()
	}
	if strings.Contains(opts.Prompt, "boom") {
		return errors.New("額度用完")
	}
	cb(agent.Event{Type: agent.EventDelta, Text: "PINEAPPLE"})
	cb(agent.Event{Type: agent.EventDone, SessionID: "forked"})
	return nil
}

func (r *sideSpy) sideCalls() []agent.RunOptions {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]agent.RunOptions(nil), r.opts...)
}

func useSideSpy(t *testing.T) *sideSpy {
	t.Helper()
	spy := &sideSpy{canceled: make(chan string, 4)}
	for _, typ := range []string{agent.TypeClaude, agent.TypeCodex} {
		agent.Register(typ, func() agent.Runner { return spy })
	}
	t.Cleanup(func() {
		agent.Register(agent.TypeClaude, func() agent.Runner { return fakeClaude{} })
		agent.Register(agent.TypeCodex, func() agent.Runner { return &codex.Runner{} })
	})
	return spy
}

func sideSession(t *testing.T, database *db.DB, agentType, agentSessionID string) *db.Session {
	t.Helper()
	s, err := database.CreateSession("side", "", t.TempDir(), "bypassPermissions", agentType, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if agentSessionID != "" {
		if err := database.UpdateAgentSessionID(s.ID, agentSessionID); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func sideAnswer(id string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["type"] == "side_answer" && m["request_id"] == id }
}

func askSide(t *testing.T, c *wsClient, id, question string) {
	t.Helper()
	c.send(t, map[string]any{"type": "side_question", "request_id": id, "data": question})
}

func (r *sideSpy) awaitCancel(t *testing.T, what string) {
	t.Helper()
	select {
	case <-r.canceled:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

func TestSideQuestionOutcomes(t *testing.T) {
	spy := useSideSpy(t)
	database, url := startShareServer(t, "mcp_agent", "room_wake")
	for _, tc := range []struct {
		name, agentType, agentSID, query, code string
		guest                                  bool
	}{
		{name: "claude owner", agentType: agent.TypeClaude, agentSID: "orig"},
		{name: "codex owner", agentType: agent.TypeCodex, agentSID: "orig"},
		{name: "no context", agentType: agent.TypeClaude, code: "no_context"},
		{name: "guest", agentType: agent.TypeClaude, agentSID: "orig", guest: true, code: "forbidden"},
		{name: "mcp", agentType: agent.TypeClaude, agentSID: "orig", query: "?fixture_source=mcp_agent", code: "forbidden"},
		{name: "room wake", agentType: agent.TypeClaude, agentSID: "orig", query: "?fixture_source=room_wake", code: "forbidden"},
		{name: "antigravity", agentType: agent.TypeAntigravity, agentSID: "orig", code: "unsupported"},
		{name: "cursor", agentType: agent.TypeCursor, agentSID: "orig", code: "unsupported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := sideSession(t, database, tc.agentType, tc.agentSID)
			addr := url(s.ID, "") + tc.query
			if tc.guest {
				_, access := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "訪客", time.Hour)
				addr = url(s.ID, access.Guest.Token)
			}
			before := len(spy.sideCalls())
			c := dialClient(t, addr)
			sync := c.await(t, "sync", isType("sync"))
			if want := tc.code == "" || tc.code == "no_context"; sync["side_supported"] != want {
				t.Errorf("side_supported=%v want %v", sync["side_supported"], want)
			}
			askSide(t, c, "q", "代號是什麼？")
			got := c.await(t, "answer", sideAnswer("q"))
			if tc.code != "" {
				if got["code"] != tc.code || got["content"] == "" || len(spy.sideCalls()) != before {
					t.Fatalf("got=%v", got)
				}
				return
			}
			if got["code"] != nil || got["content"] != "PINEAPPLE" {
				t.Fatalf("got=%v", got)
			}
			opts := spy.sideCalls()[before]
			if opts.SessionID != "orig" || opts.WorkDir != s.WorkDir || !strings.HasSuffix(opts.Prompt, "代號是什麼？") || opts.Steer != nil {
				t.Fatalf("opts=%+v", opts)
			}
		})
	}
}

// 側問前後的訊息、佇列與 agent 對話 ID 都不變，下一個一般回合仍續接原對話。
func TestSideQuestionLeavesConversationAlone(t *testing.T) {
	spy := useSideSpy(t)
	database, url := startShareServer(t)
	s := sideSession(t, database, agent.TypeCodex, "orig")
	asker, other := dialClient(t, url(s.ID, "")), dialClient(t, url(s.ID, ""))
	asker.await(t, "sync", isType("sync"))
	other.await(t, "sync", isType("sync"))

	// 主任務執行中、佇列裡有一則。
	asker.send(t, map[string]any{"type": "input", "data": "block main", "request_id": "main"})
	waitFor(t, "main running", func() bool { return taskIsActive(s.ID) })
	asker.send(t, map[string]any{"type": "input", "data": "queued", "request_id": "queued"})
	waitFor(t, "queued", func() bool { q, _ := database.ListQueuedMessages(s.ID); return len(q) == 1 })
	msgs, _ := database.ListMessages(s.ID)

	askSide(t, asker, "ok", "代號？")
	asker.await(t, "answer", sideAnswer("ok"))
	askSide(t, asker, "bad", "boom")
	if got := asker.await(t, "failure", sideAnswer("bad")); got["code"] != "failed" || got["content"] != "額度用完" {
		t.Fatalf("got=%v", got)
	}

	after, _ := database.ListMessages(s.ID)
	queue, _ := database.ListQueuedMessages(s.ID)
	now, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(msgs) || len(queue) != 1 || now.AgentSessionID != "orig" || now.Status != db.SessionStatusRunning || !taskIsActive(s.ID) {
		t.Fatalf("側問改到主對話：訊息 %d→%d 佇列 %d 會話 %+v", len(msgs), len(after), len(queue), now)
	}
	if paused, _ := database.QueuePaused(s.ID); paused {
		t.Fatal("側問失敗不該暫停佇列")
	}
	other.barrier(t)
	if other.count(isType("side_answer")) > 0 {
		t.Fatal("答案不該送給別的連線")
	}

	fakeGate <- nil
	waitFor(t, "queued turn done", func() bool { return strings.HasSuffix(lastReply(database, s.ID), "queued") && !taskIsActive(s.ID) })
	spy.mu.Lock()
	defer spy.mu.Unlock()
	for _, id := range spy.turnIDs {
		if id != "orig" {
			t.Fatalf("一般回合續接了 %q", id)
		}
	}
}

func TestSideQuestionStops(t *testing.T) {
	spy := useSideSpy(t)
	database, url := startShareServer(t)
	s := sideSession(t, database, agent.TypeClaude, "orig")
	c := dialClient(t, url(s.ID, ""))
	c.await(t, "sync", isType("sync"))
	started := func(n int) { t.Helper(); waitFor(t, "started", func() bool { return len(spy.sideCalls()) == n }) }

	askSide(t, c, "a", "hang a")
	started(1)
	c.send(t, map[string]any{"type": "side_question_cancel", "request_id": "old"}) // 晚到的取消不影響目前這則
	askSide(t, c, "b", "hang b")
	started(2)
	if got := <-spy.canceled; !strings.HasSuffix(got, "hang a") {
		t.Fatalf("新的側問應取代舊的，停掉的是 %q", got)
	}
	c.send(t, map[string]any{"type": "side_question_cancel", "request_id": "a"})
	c.barrier(t)
	if len(spy.canceled) != 0 {
		t.Fatal("別則的取消不該停掉目前這則")
	}
	c.send(t, map[string]any{"type": "side_question_cancel", "request_id": "b"})
	spy.awaitCancel(t, "取消沒有停掉側問")

	askSide(t, c, "c", "hang c")
	started(3)
	_ = c.conn.Close()
	spy.awaitCancel(t, "斷線沒有停掉側問")
	if c.count(isType("side_answer")) > 0 {
		t.Fatal("被取消的側問不該回覆")
	}

	old := sideTimeout
	sideTimeout = 50 * time.Millisecond
	t.Cleanup(func() { sideTimeout = old })
	c2 := dialClient(t, url(s.ID, ""))
	askSide(t, c2, "d", "hang d")
	if got := c2.await(t, "timeout", sideAnswer("d")); got["code"] != "timeout" {
		t.Fatalf("got=%v", got)
	}
}
