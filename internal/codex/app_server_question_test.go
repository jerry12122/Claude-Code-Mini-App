package codex

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAppServerNativeQuestionAnswers(t *testing.T) {
	for _, name := range []string{"plan_questions", "plan_questions_int_id", "plan_questions_secret_followup", "plan_questions_bad_id", "plan_questions_nonblocking", "plan_questions_eof", "plan_questions_resolved", "plan_questions_oversize", "plan_questions_wrong_thread", "plan_questions_duplicate_id"} {
		t.Run(name, func(t *testing.T) {
			cwd, trace := setupFakeCodexBin(t, name)
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			var events []agent.Event
			calls := 0
			err := (&Runner{}).Run(ctx, agent.RunOptions{WorkDir: cwd, Prompt: "synthetic Plan turn", ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"}, RequestQuestion: func(ctx context.Context, q []agent.Question) (map[string][]string, error) {
				calls++
				if name == "plan_questions_eof" || name == "plan_questions_resolved" {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				if len(q) != 2 || q[0].ID != "choice" || q[1].ID != "secret" || q[0].Question != q[1].Question || q[1].Options != nil || !q[1].IsSecret {
					return nil, context.Canceled
				}
				return map[string][]string{"choice": {"Yes"}, "secret": {"WS_PRIVATE_ANSWER"}}, nil
			}}, collectEvents(&events))
			var answers []fakeTraceEntry
			for _, e := range readFakeTrace(t, trace) {
				var wire fakeRPCMsg
				if e.Kind == "stdin" && json.Unmarshal(e.Message, &wire) == nil && len(wire.Result) > 0 {
					answers = append(answers, e)
				}
			}
			switch name {
			case "plan_questions", "plan_questions_int_id":
				if err != nil || calls != 1 || len(answers) != 1 || countEventType(events, agent.EventDone) != 1 {
					t.Fatalf("question calls=%d, replies=%d, err=%v", calls, len(answers), err)
				}
				var got struct {
					ID     json.RawMessage
					Result json.RawMessage
				}
				wantID := `"question-rpc"`
				if name == "plan_questions_int_id" {
					wantID = "0"
				}
				if err := json.Unmarshal(answers[0].Message, &got); err != nil || string(got.ID) != wantID || string(got.Result) != `{"answers":{"choice":{"answers":["Yes"]},"secret":{"answers":["WS_PRIVATE_ANSWER"]}}}` {
					t.Fatal("reply shape or typed RPC ID mismatch")
				}
				if delta := collectDeltaText(events); strings.Contains(delta, "WS_PRIVATE_ANSWER") || !strings.Contains(delta, "done") {
					t.Fatal("secret leaked or ordinary output discarded")
				}
			case "plan_questions_secret_followup":
				if err == nil || calls != 1 || len(answers) != 1 || strings.Contains(err.Error(), "WS_PRIVATE_ANSWER") || countEventType(events, agent.EventDone) != 0 {
					t.Fatal("a question reflecting an earlier secret should fail before its callback")
				}
			case "plan_questions_resolved":
				if err != nil || len(answers) != 0 || countEventType(events, agent.EventDone) != 1 {
					t.Fatalf("resolved produced response or failed: %v", err)
				}
			default:
				if err == nil || len(answers) != 0 || countEventType(events, agent.EventDone) != 0 {
					t.Fatalf("invalid/EOF question produced response or success: %v", err)
				}
				if name != "plan_questions_eof" && calls != 0 {
					t.Fatalf("invalid input reached callback: %d", calls)
				}
			}
		})
	}
}
