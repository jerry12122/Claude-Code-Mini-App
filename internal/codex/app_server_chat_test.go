package codex

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestCodexSupportsSteer(t *testing.T) {
	if !(&Runner{}).SupportsSteer() {
		t.Fatal("Codex 應宣告可插話")
	}
}

func TestAppServerChatHappyAndResume(t *testing.T) {
	t.Run("new_thread", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "chat_happy")
		var events []agent.Event
		err := (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:            "hello chat",
			WorkDir:           workDir,
			SystemInstruction: "chat-dev-instr",
			ExtraArgs:         map[string]string{agent.ArgModel: "gpt-5.4", agent.ArgEffort: "high"},
		}, collectEvents(&events))
		if err != nil {
			t.Fatalf("Run error = %v events=%+v", err, events)
		}
		if collectDeltaText(events) != "chat-ok" {
			t.Fatalf("delta = %q", collectDeltaText(events))
		}
		if countEventType(events, agent.EventDone) != 1 {
			t.Fatalf("done events: %+v", events)
		}
		entries := readFakeTrace(t, tracePath)
		start, ok := findTraceMethod(entries, "thread/start")
		if !ok || strings.Contains(string(start.Message), `"sandbox"`) {
			t.Fatalf("chat thread/start should omit sandbox: %s", start.Message)
		}
		if !strings.Contains(string(start.Message), `"developerInstructions":"chat-dev-instr"`) {
			t.Fatalf("chat thread/start missing developerInstructions: %s", start.Message)
		}
		turn, ok := findTraceMethod(entries, "turn/start")
		if !ok || strings.Contains(string(turn.Message), `"collaborationMode"`) {
			t.Fatalf("chat turn/start should omit plan collaborationMode: %s", turn.Message)
		}
		if !strings.Contains(string(turn.Message), `"sandboxPolicy":{"type":"dangerFullAccess"}`) {
			t.Fatalf("chat turn/start missing sandboxPolicy: %s", turn.Message)
		}
	})

	t.Run("resume", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "chat_resume_probe")
		var events []agent.Event
		err := (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:            "continue",
			SessionID:         "thr_plan_new_1",
			WorkDir:           workDir,
			SystemInstruction: "resume-instr",
		}, collectEvents(&events))
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if collectDeltaText(events) != "ordinary-chat-resumed" {
			t.Fatalf("delta = %q", collectDeltaText(events))
		}
		entries := readFakeTrace(t, tracePath)
		if _, ok := findTraceMethod(entries, "config/read"); !ok {
			t.Fatal("resume without model should read config defaults")
		}
		resume, ok := findTraceMethod(entries, "thread/resume")
		if !ok || strings.Contains(string(resume.Message), `"sandbox"`) {
			t.Fatalf("chat resume should omit sandbox: %s", resume.Message)
		}
		if !strings.Contains(string(resume.Message), `"model":"gpt-default"`) {
			t.Fatalf("chat resume missing config default model: %s", resume.Message)
		}
		if !strings.Contains(string(resume.Message), `"developerInstructions":"resume-instr"`) {
			t.Fatalf("chat resume missing developerInstructions: %s", resume.Message)
		}
		turn, ok := findTraceMethod(entries, "turn/start")
		if !ok || !strings.Contains(string(turn.Message), `"effort":"medium"`) {
			t.Fatalf("chat resume missing config default effort: %s", turn.Message)
		}
	})
}

func TestAppServerChatSteer(t *testing.T) {
	workDir, tracePath := setupFakeCodexBin(t, "chat_steer")
	steer := make(chan agent.SteerRequest, 1)
	closed := make(chan struct{})
	done := make(chan error, 1)
	var events []agent.Event
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:  "long chat",
			WorkDir: workDir,
			Steer:   steer,
			OnSteerClosed: func() {
				close(closed)
			},
		}, collectEvents(&events))
	}()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(tracePath); err == nil {
			if _, ok := findTraceMethod(readFakeTrace(t, tracePath), "turn/start"); ok {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "please also check tests", Ack: ack}
	select {
	case err := <-ack:
		if err != nil {
			t.Fatalf("steer ack: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("steer ack timeout")
	}
	close(steer)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run error = %v events=%+v", err, events)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("chat steer run timeout")
	}
	if !strings.Contains(collectDeltaText(events), "steer-seen") {
		t.Fatalf("steer text missing: %q", collectDeltaText(events))
	}
	if _, ok := findTraceMethod(readFakeTrace(t, tracePath), "turn/steer"); !ok {
		t.Fatal("missing turn/steer")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("OnSteerClosed not called")
	}
}

func TestAppServerChatSteerRejectFallsBack(t *testing.T) {
	workDir, tracePath := setupFakeCodexBin(t, "chat_steer_reject")
	steer := make(chan agent.SteerRequest, 1)
	done := make(chan error, 1)
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:  "long chat",
			WorkDir: workDir,
			Steer:   steer,
		}, func(agent.Event) {})
	}()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(tracePath); err == nil {
			if _, ok := findTraceMethod(readFakeTrace(t, tracePath), "turn/start"); ok {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "late steer", Ack: ack}
	select {
	case err := <-ack:
		if err == nil {
			t.Fatal("rejected steer should ack error")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("steer ack timeout")
	}
	close(steer)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("turn should still complete: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("run timeout")
	}
}

func TestAppServerQuestionsSteer(t *testing.T) {
	workDir, tracePath := setupFakeCodexBin(t, "plan_steer")
	steer := make(chan agent.SteerRequest, 1)
	done := make(chan error, 1)
	var events []agent.Event
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:    "plan with steer",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			Steer:     steer,
		}, collectEvents(&events))
	}()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(tracePath); err == nil {
			if _, ok := findTraceMethod(readFakeTrace(t, tracePath), "turn/start"); ok {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "also answer this", Ack: ack}
	select {
	case err := <-ack:
		if err != nil {
			t.Fatalf("plan steer ack: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("plan steer ack timeout")
	}
	close(steer)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run error = %v events=%+v", err, events)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("plan steer timeout")
	}
	if !strings.Contains(collectDeltaText(events), "plan-steer-seen") {
		t.Fatalf("plan steer text missing: %q", collectDeltaText(events))
	}
}

func TestAppServerChatTurnFailedKeepsMessage(t *testing.T) {
	workDir, _ := setupFakeCodexBin(t, "chat_turn_failed")
	var events []agent.Event
	err := (&Runner{}).Run(context.Background(), agent.RunOptions{
		Prompt: "quota", WorkDir: workDir,
		ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4", agent.ArgEffort: "high"},
	}, collectEvents(&events))
	if err == nil || !strings.Contains(err.Error(), "You've hit your usage limit") {
		t.Fatalf("error = %v", err)
	}
	found := false
	for _, e := range events {
		if e.Type == agent.EventError && e.Err != nil && strings.Contains(e.Err.Error(), "You've hit your usage limit") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing usage-limit event: %+v", events)
	}
}

func TestAppServerChatSlowExitStillSucceeds(t *testing.T) {
	workDir, _ := setupFakeCodexBin(t, "chat_slow_exit")
	var events []agent.Event
	err := (&Runner{}).Run(context.Background(), agent.RunOptions{
		Prompt: "slow close", WorkDir: workDir,
		ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4", agent.ArgEffort: "high"},
	}, collectEvents(&events))
	if err != nil {
		t.Fatalf("slow close should not fail completed turn: %v", err)
	}
	if countEventType(events, agent.EventDone) != 1 {
		t.Fatalf("done events: %+v", events)
	}
}

func TestAppServerChatUnknownRequestContinues(t *testing.T) {
	workDir, _ := setupFakeCodexBin(t, "chat_unknown_request")
	var events []agent.Event
	err := (&Runner{}).Run(context.Background(), agent.RunOptions{
		Prompt: "elicit", WorkDir: workDir,
		ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4", agent.ArgEffort: "high"},
	}, collectEvents(&events))
	if err != nil {
		t.Fatalf("unknown request should not abort turn: %v", err)
	}
	if collectDeltaText(events) != "chat-ok" {
		t.Fatalf("delta = %q", collectDeltaText(events))
	}
}

func TestAppServerChatReasoningAndFileActivity(t *testing.T) {
	workDir, _ := setupFakeCodexBin(t, "chat_reasoning")
	var events []agent.Event
	err := (&Runner{}).Run(context.Background(), agent.RunOptions{
		Prompt: "think", WorkDir: workDir,
		ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4", agent.ArgEffort: "high"},
	}, collectEvents(&events))
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	var thinking, activity string
	for _, e := range events {
		if e.Type == agent.EventThinking {
			thinking = e.Text
		}
		if e.Type == agent.EventActivity && strings.Contains(e.Text, "a.go") {
			activity = e.Text
		}
		if e.Type == agent.EventActivity && e.Text == "思考中" {
			t.Fatal("reasoning should not emit extra activity")
		}
	}
	if thinking != "Checking files\nthinking detail" {
		t.Fatalf("thinking=%q", thinking)
	}
	if !strings.Contains(activity, "修改檔案：a.go, b.go") {
		t.Fatalf("activity=%q events=%+v", activity, events)
	}
}

func TestAppServerChatSteerBeforeTurnAcksFail(t *testing.T) {
	workDir, _ := setupFakeCodexBin(t, "chat_happy")
	steer := make(chan agent.SteerRequest, 1)
	ack := make(chan error, 1)
	done := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "too early", Ack: ack}
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt: "hello chat", WorkDir: workDir, Steer: steer,
			ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4", agent.ArgEffort: "high"},
		}, func(agent.Event) {})
	}()
	select {
	case err := <-ack:
		if err == nil {
			t.Fatal("steer before turn should ack error")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("early steer ack timeout")
	}
	close(steer)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("turn should still complete: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("run timeout")
	}
}
