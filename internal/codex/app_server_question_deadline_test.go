package codex

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAppServerQuestionDeadlineAndLateAnswer(t *testing.T) {
	for _, name := range []string{"product_cap", "parent_deadline"} {
		t.Run(name, func(t *testing.T) {
			cwd, trace := setupFakeCodexBin(t, "plan_questions")
			outer := time.Hour
			if name == "parent_deadline" {
				outer = 1200 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), outer)
			defer cancel()
			begin := time.Now()
			observed := make(chan time.Time, 1)
			var events []agent.Event
			err := (&Runner{}).Run(ctx, agent.RunOptions{WorkDir: cwd, Prompt: "late fixture answer",
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
				RequestQuestion: func(qctx context.Context, _ []agent.Question) (map[string][]string, error) {
					deadline, _ := qctx.Deadline()
					observed <- deadline
					if name == "product_cap" {
						cancel()
					}
					<-qctx.Done()
					return map[string][]string{"choice": {"late fixture answer"}}, nil
				},
			}, collectEvents(&events))
			select {
			case got := <-observed:
				if name == "product_cap" {
					if got.Before(begin.Add(10*time.Minute)) || got.After(time.Now().Add(10*time.Minute)) || !errors.Is(err, context.Canceled) {
						t.Fatalf("unexpected product cap or cancellation: deadline=%v err=%v", got, err)
					}
				} else {
					want, _ := ctx.Deadline()
					if !got.Equal(want) || !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("parent deadline not preserved: deadline=%v err=%v", got, err)
					}
				}
			default:
				t.Fatal("fake did not trigger the question")
			}
			if countEventType(events, agent.EventDone) != 0 {
				t.Fatal("timed-out turn emitted success")
			}
			for _, e := range readFakeTrace(t, trace) {
				var wire fakeRPCMsg
				if e.Kind == "stdin" && json.Unmarshal(e.Message, &wire) == nil && len(wire.Result) > 0 {
					t.Fatal("late answer reached the child")
				}
			}
		})
	}
}
