package ws

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type codexSetterTestRunner struct {
	codexModeSpyRunner
	begin  chan agent.RunOptions
	finish chan error
}

func (r *codexSetterTestRunner) SetDefaultCollaborationMode(ctx context.Context, opts agent.RunOptions) error {
	r.begin <- opts
	select {
	case err := <-r.finish:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestCodexPlanModeExitReservation(t *testing.T) {
	for _, failure := range []string{"setter", "db", "cancel", "cleanup", "success"} {
		t.Run(failure, func(t *testing.T) {
			orig, err := agent.NewRunner(agent.TypeCodex)
			if err != nil {
				t.Fatal(err)
			}
			spy := &codexSetterTestRunner{begin: make(chan agent.RunOptions, 1), finish: make(chan error, 1)}
			agent.Register(agent.TypeCodex, func() agent.Runner { return spy })
			t.Cleanup(func() { agent.Register(agent.TypeCodex, func() agent.Runner { return orig }) })
			database, dial := startShareServer(t)
			s, err := database.CreateSessionRecord(db.Session{Name: "plan exit", AgentType: agent.TypeCodex, CodexMode: db.CodexModeQuestions, WorkDir: t.TempDir(), Model: "fake-model", Effort: "high"})
			if err != nil {
				t.Fatal(err)
			}
			if err := database.UpdateModel(s.ID, "fake-model"); err != nil {
				t.Fatal(err)
			}
			if err := database.UpdateEffort(s.ID, "high"); err != nil {
				t.Fatal(err)
			}
			if err := database.UpdateAgentSessionID(s.ID, "saved-thread"); err != nil {
				t.Fatal(err)
			}
			a, b := dialClient(t, dial(s.ID, "")), dialClient(t, dial(s.ID, ""))
			a.await(t, "first sync", isType("sync"))
			b.await(t, "second sync", isType("sync"))
			a.send(t, map[string]any{"type": "set_codex_mode", "mode": "exec"})
			select {
			case opts := <-spy.begin:
				if opts.SessionID != "saved-thread" || opts.Prompt != "" || opts.WorkDir != s.WorkDir || opts.ExtraArgs[agent.ArgModel] != "fake-model" || opts.ExtraArgs[agent.ArgEffort] != "high" {
					t.Fatalf("unexpected setter opts: %+v", opts)
				}
			case <-time.After(time.Second):
				t.Fatal("owner switch did not start Default setter")
			}
			b.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
			if got := b.await(t, "competing mode", isType("error")); got["code"] != "busy" {
				t.Fatal(got)
			}
			b.send(t, map[string]any{"type": "input", "data": "must not start", "request_id": "blocked"})
			if got := b.await(t, "competing input", isType("input_rejected")); got["code"] != "busy" {
				t.Fatal(got)
			}
			cur, _ := database.GetSession(s.ID)
			if cur.CodexMode != "questions" || spy.calls.Load() != 0 || a.count(isType("codex_mode_changed")) != 0 {
				t.Fatal("mode committed or turn started before setter exit")
			}
			switch failure {
			case "setter":
				spy.finish <- errors.New("setter failure")
			case "cleanup":
				spy.finish <- agent.ErrProcessCleanupUnconfirmed
			case "db":
				if _, err := database.Exec("CREATE TRIGGER block_plan_exit BEFORE UPDATE OF codex_mode ON sessions BEGIN SELECT RAISE(ABORT,'failed'); END"); err != nil {
					t.Fatal(err)
				}
				spy.finish <- nil
			case "cancel":
				a.send(t, map[string]any{"type": "interrupt"})
			default:
				spy.finish <- nil
			}
			expected := "questions"
			if failure == "success" {
				expected = "exec"
				a.await(t, "confirmed exit", isType("codex_mode_changed"))
			} else {
				wantCode := "failed"
				if failure == "cleanup" {
					wantCode = "cleanup_unconfirmed"
				}
				if got := a.await(t, "failed exit", isType("error")); got["code"] != wantCode {
					t.Fatal(got)
				}
				b.barrier(t)
				if b.count(isType("codex_mode_changed")) != 0 {
					t.Fatal("failed exit broadcast success")
				}
			}
			cur, _ = database.GetSession(s.ID)
			if cur.CodexMode != expected || cur.AgentSessionID != "saved-thread" || spy.calls.Load() != 0 {
				t.Fatalf("mode/thread/run mismatch: %+v", cur)
			}
			if n, err := database.CountQueuedMessages(s.ID); err != nil || n != 0 {
				t.Fatalf("queue count=%d err=%v", n, err)
			}
		})
	}
}

type codexQuestionTestRunner struct {
	starts     chan agent.RunOptions
	answers    chan map[string][]string
	cancelled  chan struct{}
	cleanup    chan struct{}
	cleanupErr error
}

func (*codexQuestionTestRunner) Name() string { return "synthetic-codex" }
func (r *codexQuestionTestRunner) Run(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) error {
	r.starts <- opts
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: "synthetic-thread"})
	if opts.RequestQuestion == nil {
		return errors.New("question callback missing")
	}
	answers, err := opts.RequestQuestion(ctx, []agent.Question{
		{ID: "choose", Question: "相同題目", Options: []agent.QuestionOption{{Label: "Yes"}}},
		{ID: "secret", Question: "相同題目", IsSecret: true},
	})
	if err != nil {
		if r.cancelled != nil {
			r.cancelled <- struct{}{}
			<-r.cleanup
		}
		if r.cleanupErr != nil {
			err = errors.Join(err, r.cleanupErr)
			cb(agent.Event{Type: agent.EventError, Err: err})
		}
		return err
	}
	r.answers <- answers
	cb(agent.Event{Type: agent.EventDelta, Text: "收到回答"})
	cb(agent.Event{Type: agent.EventDone})
	return nil
}

func TestCodexPlanOwnerQuestionLifecycle(t *testing.T) {
	orig, err := agent.NewRunner(agent.TypeCodex)
	if err != nil {
		t.Fatal(err)
	}
	spy := &codexQuestionTestRunner{starts: make(chan agent.RunOptions, 3), answers: make(chan map[string][]string, 3)}
	agent.Register(agent.TypeCodex, func() agent.Runner { return spy })
	t.Cleanup(func() { agent.Register(agent.TypeCodex, func() agent.Runner { return orig }) })
	database, dial := startShareServer(t)
	s, err := database.CreateSessionRecord(db.Session{Name: "Plan", AgentType: agent.TypeCodex, CodexMode: db.CodexModeQuestions})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := database.CreateSessionRecord(db.Session{Name: "foreign", AgentType: agent.TypeCodex})
	if err != nil {
		t.Fatal(err)
	}
	_, ga := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "訪客", time.Hour)
	a, g, x := dialClient(t, dial(s.ID, "")), dialClient(t, dial(s.ID, ga.Guest.Token)), dialClient(t, dial(foreign.ID, ""))
	a.await(t, "owner sync", isType("sync"))
	g.await(t, "guest sync", isType("sync"))
	x.await(t, "foreign sync", isType("sync"))
	a.send(t, map[string]any{"type": "input", "request_id": "plan-first", "data": "synthetic user turn"})
	first := a.await(t, "native question", isType("question_request"))
	id := first["question"].(map[string]any)["request_id"].(string)
	if len(spy.starts) != 1 || !taskIsActive(s.ID) {
		t.Fatal("waiting turn must remain active")
	}
	opts := <-spy.starts
	if opts.ExtraArgs[agent.ArgCodexMode] != "questions" {
		t.Fatal("wrong execution route")
	}
	a.conn.Close()
	b, c := dialClient(t, dial(s.ID, "")), dialClient(t, dial(s.ID, ""))
	for _, owner := range []*wsClient{b, c} {
		sync := owner.await(t, "awaiting input sync", isType("sync"))
		if sync["value"] != StateAwaitingInput {
			t.Fatal(sync)
		}
		q := owner.await(t, "restored question", isType("question_request"))["question"].(map[string]any)
		if q["request_id"] != id {
			t.Fatal("reconnect created a new request")
		}
	}
	const secret = "SYNTHETIC_PRIVATE_WS_VALUE"
	valid := map[string]any{"type": "question_answer", "request_id": id, "answers": []map[string]any{
		{"question_id": "choose", "selected": []string{"Yes"}},
		{"question_id": "secret", "text": secret},
	}}
	for _, forbidden := range []*wsClient{g, x} {
		forbidden.send(t, valid)
		forbidden.await(t, "invalid owner/scope", isType("question_error"))
	}
	b.send(t, map[string]any{"type": "question_answer", "request_id": id, "answers": []map[string]any{
		{"question_id": "choose", "text": "Other"}, {"question_id": "secret", "text": secret},
	}})
	b.await(t, "Other forbidden", isType("question_error"))
	if len(spy.answers) != 0 || !taskIsActive(s.ID) {
		t.Fatal("invalid answer unblocked the turn")
	}
	b.send(t, valid)
	c.send(t, valid)
	select {
	case answers := <-spy.answers:
		if len(answers["choose"]) != 1 || answers["choose"][0] != "Yes" || len(answers["secret"]) != 1 || answers["secret"][0] != secret {
			t.Fatal("answers did not preserve IDs")
		}
	case <-time.After(time.Second):
		t.Fatal("no valid answer forwarded")
	}
	waitFor(t, "one owner rejected", func() bool { return b.count(isType("question_error"))+c.count(isType("question_error")) == 2 })
	b.await(t, "question resolved", isType("question_resolved"))
	waitFor(t, "task exited", func() bool { return !taskIsActive(s.ID) })
	fresh := dialClient(t, dial(s.ID, ""))
	fresh.await(t, "new sync", isType("sync"))
	for _, client := range []*wsClient{b, c, g, fresh} {
		client.barrier(t)
		client.mu.Lock()
		payload, _ := json.Marshal(client.msgs)
		client.mu.Unlock()
		if strings.Contains(string(payload), secret) {
			t.Fatal("secret leaked into WS or history")
		}
	}
	if g.count(isType("question_request")) != 0 || fresh.count(isType("question_request")) != 0 || len(spy.starts) != 0 || len(spy.answers) != 0 {
		t.Fatal("question or answer leaked or replayed")
	}
}

func TestCodexPlanStopAndRunNowWaitForOldTurn(t *testing.T) {
	for _, command := range []string{"interrupt", "queue_run_now", "unconfirmed"} {
		t.Run(command, func(t *testing.T) {
			orig, err := agent.NewRunner(agent.TypeCodex)
			if err != nil {
				t.Fatal(err)
			}
			spy := &codexQuestionTestRunner{starts: make(chan agent.RunOptions, 3), answers: make(chan map[string][]string, 2), cancelled: make(chan struct{}, 1), cleanup: make(chan struct{}, 1)}
			agent.Register(agent.TypeCodex, func() agent.Runner { return spy })
			t.Cleanup(func() { agent.Register(agent.TypeCodex, func() agent.Runner { return orig }) })
			database, dial := startShareServer(t)
			t.Cleanup(func() { close(spy.cleanup) })
			if command == "unconfirmed" {
				spy.cleanupErr = agent.ErrProcessCleanupUnconfirmed
			}
			s, err := database.CreateSessionRecord(db.Session{Name: "等待收尾", AgentType: agent.TypeCodex, CodexMode: db.CodexModeQuestions})
			if err != nil {
				t.Fatal(err)
			}
			a, b := dialClient(t, dial(s.ID, "")), dialClient(t, dial(s.ID, ""))
			a.await(t, "owner sync", isType("sync"))
			b.await(t, "other owner sync", isType("sync"))
			a.send(t, map[string]any{"type": "input", "request_id": "first", "data": "等待第一輪"})
			first := a.await(t, "first question", isType("question_request"))["question"].(map[string]any)["request_id"]
			<-spy.starts
			a.send(t, map[string]any{"type": "input", "request_id": "second", "data": "第二輪"})
			a.await(t, "second receipt", func(m map[string]any) bool { return m["type"] == "input_accepted" && m["request_id"] == "second" })
			queued, err := database.ListQueuedMessages(s.ID)
			if err != nil || len(queued) != 1 {
				t.Fatalf("queue=%v err=%v", queued, err)
			}
			action := command
			if action == "unconfirmed" {
				action = "queue_run_now"
			}
			a.send(t, map[string]any{"type": action, "id": queued[0].ID})
			select {
			case <-spy.cancelled:
			case <-time.After(time.Second):
				t.Fatal("first turn was not cancelled")
			}
			answer := func(id any) map[string]any {
				return map[string]any{"type": "question_answer", "request_id": id, "answers": []map[string]any{
					{"question_id": "choose", "selected": []string{"Yes"}},
					{"question_id": "secret", "text": "fixture"},
				}}
			}
			b.send(t, answer(first))
			b.await(t, "old answer rejected", isType("question_error"))
			b.await(t, "old card cleared", isType("question_resolved"))
			if len(spy.answers) != 0 || len(spy.starts) != 0 {
				t.Fatal("late answer forwarded or next turn started before cleanup")
			}
			if command == "interrupt" {
				if paused, err := database.QueuePaused(s.ID); err != nil || !paused || !taskIsActive(s.ID) {
					t.Fatal("Stop must pause the queue and retain active state through cleanup")
				}
			}
			spy.cleanup <- struct{}{}
			if command == "unconfirmed" {
				a.barrier(t)
				if len(spy.starts) != 0 {
					t.Fatal("RunNow launched after cleanup failed")
				}
				if a.count(func(m map[string]any) bool { return m["type"] == "error" && m["code"] == "cleanup_unconfirmed" }) != 1 {
					t.Fatal("RunNow should reject once with cleanup failure")
				}
				// 移除測試中的記憶體快取，確認持久化紀錄也能阻擋另一條 owner 連線。
				codexCleanupFailures.Delete(s.ID)
				for _, msg := range []map[string]any{
					{"type": "input", "request_id": "third", "data": "must not start"},
					{"type": "set_codex_mode", "request_id": "switch", "mode": "exec"},
				} {
					b.send(t, msg)
					b.await(t, "blocked by uncertain cleanup", func(m map[string]any) bool {
						return m["request_id"] == msg["request_id"] && m["code"] == "cleanup_unconfirmed"
					})
				}
				cur, err := database.GetSession(s.ID)
				if err != nil || cur.CodexMode != db.CodexModeQuestions || cur.AgentSessionID != "synthetic-thread" {
					t.Fatalf("mode/thread changed: %+v %v", cur, err)
				}
				if len(spy.starts) != 0 || len(spy.answers) != 0 {
					t.Fatal("cleanup failure allowed a new turn or late answer")
				}
				if n, err := database.CountQueuedMessages(s.ID); err != nil || n != 1 {
					t.Fatalf("unexpected queue count %d: %v", n, err)
				}
				return
			}
			if command == "interrupt" {
				waitFor(t, "stopped", func() bool { return !taskIsActive(s.ID) })
				b.barrier(t)
				if len(spy.starts) != 0 {
					t.Fatal("Stop drained the queue")
				}
				b.send(t, map[string]any{"type": "queue_resume"})
			}
			next := b.await(t, "next question", func(m map[string]any) bool {
				return m["type"] == "question_request" && m["question"].(map[string]any)["request_id"] != first
			})["question"].(map[string]any)["request_id"]
			opts := <-spy.starts
			if opts.SessionID != "synthetic-thread" || !strings.Contains(opts.Prompt, "第二輪") || (command == "queue_run_now") != strings.Contains(opts.Prompt, runNowNotice) {
				t.Fatalf("successor changed thread or prompt: %+v", opts)
			}
			b.send(t, answer(next))
			select {
			case <-spy.answers:
			case <-time.After(time.Second):
				t.Fatal("valid successor answer was not forwarded")
			}
			waitFor(t, "successor exited", func() bool { return !taskIsActive(s.ID) })
			if n, err := database.CountQueuedMessages(s.ID); err != nil || n != 0 {
				t.Fatalf("queue count %d: %v", n, err)
			}
		})
	}
}
