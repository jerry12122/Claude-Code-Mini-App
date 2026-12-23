package antigravity

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAntigravitySupportsSteer(t *testing.T) {
	if !(&Runner{}).SupportsSteer() {
		t.Fatal("Antigravity 應宣告可插話")
	}
}

func TestACPSteerSecondPrompt(t *testing.T) {
	log := setupACPRunnerTest(t, "session-steer")
	steer := make(chan agent.SteerRequest, 1)
	done := make(chan error, 1)
	var text string
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt: "long agy turn",
			Steer:  steer,
		}, func(e agent.Event) {
			if e.Type == agent.EventDelta {
				text += e.Text
			}
		})
	}()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(text, "working") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(text, "working") {
		t.Fatal("first prompt did not start")
	}
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "also check this", Ack: ack}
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
			t.Fatalf("Run error = %v text=%q", err, text)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("agy steer timeout")
	}
	if !strings.Contains(text, "steer-seen") {
		t.Fatalf("steer text missing: %q", text)
	}
	prompts := 0
	for _, req := range readACPSessionLog(t, log) {
		if req.Method == "session/prompt" {
			prompts++
		}
	}
	if prompts != 2 {
		t.Fatalf("prompt count = %d, want 2", prompts)
	}
}

func TestACPSteerSecondPromptErrorKeepsTurn(t *testing.T) {
	setupACPRunnerTest(t, "session-steer-second-fail")
	steer := make(chan agent.SteerRequest, 1)
	done := make(chan error, 1)
	var text string
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt: "long agy turn",
			Steer:  steer,
		}, func(e agent.Event) {
			if e.Type == agent.EventDelta {
				text += e.Text
			}
		})
	}()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(text, "working") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "also check this", Ack: ack}
	select {
	case <-ack:
	case <-time.After(4 * time.Second):
		t.Fatal("steer ack timeout")
	}
	close(steer)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("second prompt error should not fail original turn: %v text=%q", err, text)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("agy steer timeout")
	}
	if !strings.Contains(text, "插話沒有送進去") {
		t.Fatalf("missing steer miss notice: %q", text)
	}
}

func TestACPSteerFirstPromptErrorContinues(t *testing.T) {
	setupACPRunnerTest(t, "session-steer-first-fail")
	steer := make(chan agent.SteerRequest, 1)
	done := make(chan error, 1)
	var text string
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt: "long agy turn",
			Steer:  steer,
		}, func(e agent.Event) {
			if e.Type == agent.EventDelta {
				text += e.Text
			}
		})
	}()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(text, "working") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "also check this", Ack: ack}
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
			t.Fatalf("superseded first prompt should not fail turn: %v text=%q", err, text)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("agy steer timeout")
	}
	if !strings.Contains(text, "steer-seen") {
		t.Fatalf("steer text missing: %q", text)
	}
}

func TestACPSteerBeforePromptAcksFail(t *testing.T) {
	setupACPRunnerTest(t, "session")
	steer := make(chan agent.SteerRequest, 1)
	ack := make(chan error, 1)
	done := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "too early", Ack: ack}
	go func() {
		done <- (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt: "short agy turn",
			Steer:  steer,
		}, func(agent.Event) {})
	}()
	select {
	case err := <-ack:
		if err == nil {
			t.Fatal("steer before prompt should ack error")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("early steer ack timeout")
	}
	close(steer)
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("run timeout")
	}
}

func TestCompactRejectsSteer(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CC_AGY_BIN", bin)
	t.Setenv("FAKE_AGY_PRINT", "stream")
	steer := make(chan agent.SteerRequest, 1)
	closed := make(chan struct{})
	ack := make(chan error, 1)
	go func() {
		time.Sleep(30 * time.Millisecond)
		steer <- agent.SteerRequest{Text: "nope", Ack: ack}
	}()
	err = (&Runner{}).Run(context.Background(), agent.RunOptions{
		Prompt: "/compact", SessionID: "c1", Steer: steer,
		OnSteerClosed: func() { close(closed) },
	}, func(agent.Event) {})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("compact should close steer")
	}
	select {
	case got := <-ack:
		if got == nil {
			t.Fatal("compact steer should fail")
		}
	case <-time.After(time.Second):
		close(steer)
		t.Fatal("compact steer ack timeout")
	}
	close(steer)
}
