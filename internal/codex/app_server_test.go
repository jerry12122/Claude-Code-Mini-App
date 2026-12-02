package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func collectEvents(cbEvents *[]agent.Event) agent.EventCallback {
	return func(ev agent.Event) {
		*cbEvents = append(*cbEvents, ev)
	}
}

func countEventType(events []agent.Event, typ agent.EventType) int {
	n := 0
	for _, e := range events {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func collectDeltaText(events []agent.Event) string {
	var b strings.Builder
	for _, e := range events {
		if e.Type == agent.EventDelta {
			b.WriteString(e.Text)
		}
	}
	return b.String()
}

func findTraceMethod(entries []fakeTraceEntry, method string) (fakeTraceEntry, bool) {
	for _, e := range entries {
		if e.Kind == "stdin" && e.Method == method {
			return e, true
		}
	}
	return fakeTraceEntry{}, false
}

func TestAppServerQuestionsNewAndResumeLifecycle(t *testing.T) {
	t.Run("new_thread", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_new_happy")
		var events []agent.Event
		r := &Runner{}
		err := r.Run(context.Background(), agent.RunOptions{
			Prompt:            "Design a safe migration",
			WorkDir:           workDir,
			SystemInstruction: "SYNTHETIC_SYS_INSTR_ONLY_ON_START",
			ExtraArgs: map[string]string{
				agent.ArgCodexMode: "questions",
				agent.ArgModel:     "gpt-5.4",
				agent.ArgEffort:    "high",
			},
		}, collectEvents(&events))
		if err != nil {
			t.Fatalf("Run error = %v, events = %+v", err, events)
		}
		if countEventType(events, agent.EventDone) != 1 {
			t.Fatalf("expected exactly 1 EventDone, got %+v", events)
		}
		if events[len(events)-1].Type != agent.EventDone {
			t.Fatalf("last event = %v, want EventDone", events[len(events)-1].Type)
		}
		if countEventType(events, agent.EventError) != 0 {
			t.Fatalf("unexpected EventError: %+v", events)
		}
		if events[0].Type != agent.EventSessionInit || events[0].SessionID != "thr_plan_new_1" {
			t.Fatalf("expected EventSessionInit(thr_plan_new_1), got %+v", events[0])
		}
		if got := collectDeltaText(events); got != "First segment\n\nSecond block" {
			t.Fatalf("delta text = %q, want %q", got, "First segment\n\nSecond block")
		}
		if countEventType(events, agent.EventThinking) == 0 || countEventType(events, agent.EventActivity) == 0 {
			t.Fatalf("expected thinking and activity events, got %+v", events)
		}

		entries := readFakeTrace(t, tracePath)
		if entries[0].Kind != "start" || !slices.Equal(entries[0].Args, []string{"app-server"}) {
			t.Fatalf("unexpected fake child argv: %+v", entries[0])
		}
		if _, ok := findTraceMethod(entries, "initialized"); !ok {
			t.Fatal("missing initialized notification")
		}
		initEntry, ok := findTraceMethod(entries, "initialize")
		if !ok || !strings.Contains(string(initEntry.Message), `"experimentalApi":true`) {
			t.Fatalf("initialize missing experimentalApi: %s", string(initEntry.Message))
		}
		tsEntry, ok := findTraceMethod(entries, "thread/start")
		if !ok {
			t.Fatal("missing thread/start")
		}
		var ts struct {
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(tsEntry.Message, &ts); err != nil {
			t.Fatal(err)
		}
		if ts.Params["approvalPolicy"] != "never" || ts.Params["sandbox"] != "read-only" || ts.Params["cwd"] != workDir {
			t.Fatalf("unexpected thread/start params: %+v", ts.Params)
		}
		if ts.Params["developerInstructions"] != "SYNTHETIC_SYS_INSTR_ONLY_ON_START" {
			t.Fatalf("developerInstructions missing on thread/start: %+v", ts.Params)
		}

		turnEntry, ok := findTraceMethod(entries, "turn/start")
		if !ok {
			t.Fatal("missing turn/start")
		}
		var turn struct {
			Params struct {
				ThreadID          string `json:"threadId"`
				Model             string `json:"model"`
				Effort            string `json:"effort"`
				CollaborationMode struct {
					Mode     string         `json:"mode"`
					Settings map[string]any `json:"settings"`
				} `json:"collaborationMode"`
			} `json:"params"`
		}
		if err := json.Unmarshal(turnEntry.Message, &turn); err != nil {
			t.Fatal(err)
		}
		if turn.Params.ThreadID != "thr_plan_new_1" || turn.Params.Model != "gpt-5.4" || turn.Params.Effort != "high" {
			t.Fatalf("unexpected turn/start params: %+v", turn.Params)
		}
		if turn.Params.CollaborationMode.Mode != "plan" {
			t.Fatalf("collaborationMode.mode = %q, want plan", turn.Params.CollaborationMode.Mode)
		}
		devInstr, exists := turn.Params.CollaborationMode.Settings["developer_instructions"]
		if !exists || devInstr != nil {
			t.Fatalf("collaborationMode.settings.developer_instructions = (%v, %v), want explicit null", devInstr, exists)
		}
		if last := entries[len(entries)-1]; last.Kind != "exit" || last.ExitCode == nil || *last.ExitCode != 0 {
			t.Fatalf("expected clean exit 0, got %+v", last)
		}
	})

	t.Run("resume_thread_skips_developer_instructions", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_resume_happy")
		var events []agent.Event
		r := &Runner{}
		err := r.Run(context.Background(), agent.RunOptions{
			SessionID:         "thr_existing_42",
			Prompt:            "Refine step 2",
			WorkDir:           workDir,
			SystemInstruction: "SHOULD_NOT_BE_RESENT_ON_RESUME",
			ExtraArgs: map[string]string{
				agent.ArgCodexMode: "questions",
				agent.ArgModel:     "gpt-5.4",
				agent.ArgEffort:    "medium",
			},
		}, collectEvents(&events))
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if countEventType(events, agent.EventDone) != 1 {
			t.Fatalf("expected 1 EventDone, got %+v", events)
		}
		if got := collectDeltaText(events); got != "First segment\n\nSecond block" {
			t.Fatalf("delta = %q", got)
		}
		entries := readFakeTrace(t, tracePath)
		if _, ok := findTraceMethod(entries, "thread/start"); ok {
			t.Fatal("thread/start must not be called when SessionID is provided")
		}
		resEntry, ok := findTraceMethod(entries, "thread/resume")
		if !ok {
			t.Fatal("expected thread/resume")
		}
		if strings.Contains(string(resEntry.Message), "SHOULD_NOT_BE_RESENT_ON_RESUME") {
			t.Fatalf("thread/resume leaked SystemInstruction: %s", string(resEntry.Message))
		}
		turnEntry, ok := findTraceMethod(entries, "turn/start")
		if !ok || strings.Contains(string(turnEntry.Message), "SHOULD_NOT_BE_RESENT_ON_RESUME") {
			t.Fatalf("turn/start leaked SystemInstruction or missing: %+v", turnEntry)
		}
	})

	t.Run("resume_mismatch_rejected", func(t *testing.T) {
		for _, tc := range []string{"plan_resume_wrong_thread", "plan_resume_wrong_cwd"} {
			t.Run(tc, func(t *testing.T) {
				workDir, tracePath := setupFakeCodexBin(t, tc)
				var events []agent.Event
				r := &Runner{}
				err := r.Run(context.Background(), agent.RunOptions{
					SessionID: "thr_expected",
					Prompt:    "hi",
					WorkDir:   workDir,
					ExtraArgs: map[string]string{agent.ArgCodexMode: "questions", agent.ArgModel: "gpt-5.4"},
				}, collectEvents(&events))
				if err == nil {
					t.Fatal("expected mismatch error, got nil")
				}
				if countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) == 0 {
					t.Fatalf("expected EventError and 0 EventDone, got %+v", events)
				}
				entries := readFakeTrace(t, tracePath)
				if entries[0].Kind != "start" || !slices.Equal(entries[0].Args, []string{"app-server"}) {
					t.Fatalf("unexpected child args: %+v", entries[0])
				}
				if _, ok := findTraceMethod(entries, "thread/resume"); !ok {
					t.Fatal("expected thread/resume to run before mismatch check")
				}
				if _, ok := findTraceMethod(entries, "turn/start"); ok {
					t.Fatal("turn/start must not run after thread/resume mismatch")
				}
			})
		}
	})
}

func TestAppServerModeValidationAndExecPreserved(t *testing.T) {
	t.Run("invalid_mode_fails_without_fallback", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_new_happy")
		var events []agent.Event
		r := &Runner{}
		err := r.Run(context.Background(), agent.RunOptions{
			Prompt:    "hello",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "bogus"},
		}, collectEvents(&events))
		if err == nil {
			t.Fatal("expected error for invalid codex_mode")
		}
		if countEventType(events, agent.EventError) == 0 || countEventType(events, agent.EventDone) != 0 {
			t.Fatalf("unexpected events: %+v", events)
		}
		if _, errRead := readFakeTraceOrNil(tracePath); errRead == nil {
			t.Fatal("fake child must not be launched on invalid codex_mode")
		}
	})

	t.Run("ordinary_exec_buildArgs_unchanged", func(t *testing.T) {
		for _, mode := range []string{"", "exec"} {
			args := buildArgs(agent.RunOptions{
				Prompt:    "hi",
				WorkDir:   "/tmp/w",
				ExtraArgs: map[string]string{agent.ArgCodexMode: mode, agent.ArgModel: "gpt-5.4"},
			})
			if len(args) == 0 || args[0] != "exec" {
				t.Fatalf("mode %q args = %v, want exec prefix", mode, args)
			}
			for _, a := range args {
				if strings.Contains(a, "codex_mode") || a == "app-server" {
					t.Fatalf("ordinary exec leaked mode flag: %v", args)
				}
			}
		}
	})

	t.Run("secret_instruction_not_leaked_in_error", func(t *testing.T) {
		workDir, _ := setupFakeCodexBin(t, "plan_malformed_json")
		secret := "SUPER_SECRET_SYSTEM_MARKER_9911"
		var events []agent.Event
		r := &Runner{}
		err := r.Run(context.Background(), agent.RunOptions{
			Prompt:            "secret prompt payload",
			WorkDir:           workDir,
			SystemInstruction: secret,
			ExtraArgs:         map[string]string{agent.ArgCodexMode: "questions"},
		}, collectEvents(&events))
		if err == nil {
			t.Fatal("expected error")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked SystemInstruction: %v", err)
		}
	})
}

func TestAppServerRequestUserInputAndUnsolicitedFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name     string
		scenario string
		wantID   string
	}{
		{name: "requestUserInput_int_zero", scenario: "plan_request_user_input_int_id", wantID: "0"},
		{name: "requestUserInput_string_id", scenario: "plan_request_user_input_str_id", wantID: `"req-abc-9"`},
		{name: "unsolicited_permission_request", scenario: "plan_unsolicited_permission", wantID: "7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workDir, tracePath := setupFakeCodexBin(t, tc.scenario)
			var events []agent.Event
			r := &Runner{}
			err := r.Run(context.Background(), agent.RunOptions{
				Prompt:    "ask a question",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions", agent.ArgModel: "gpt-5.4"},
			}, collectEvents(&events))
			if err == nil {
				t.Fatal("expected unsupported error, got nil")
			}
			if countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) == 0 {
				t.Fatalf("expected EventError and 0 EventDone, got %+v", events)
			}

			entries := readFakeTrace(t, tracePath)
			var errReply *fakeTraceEntry
			for i := range entries {
				e := &entries[i]
				if e.Kind == "stdin" && e.Method == "" && len(e.ID) > 0 {
					errReply = e
					break
				}
			}
			if errReply == nil {
				t.Fatalf("expected JSON-RPC error response to server request; trace = %+v", entries)
			}
			if strings.TrimSpace(string(errReply.ID)) != tc.wantID {
				t.Fatalf("reply ID = %s, want exact %s", string(errReply.ID), tc.wantID)
			}
			var msgObj fakeRPCMsg
			if err := json.Unmarshal(errReply.Message, &msgObj); err != nil {
				t.Fatal(err)
			}
			if len(msgObj.Error) == 0 || len(msgObj.Result) != 0 {
				t.Fatalf("must send JSON-RPC error and zero answers, got %s", string(errReply.Message))
			}
			for _, e := range entries {
				if e.Kind == "start" && !slices.Equal(e.Args, []string{"app-server"}) {
					t.Fatalf("unexpected fallback exec invocation: %+v", e)
				}
			}
		})
	}
}

func TestAppServerProtocolErrorsPartialLineEOFCancel(t *testing.T) {
	t.Run("partial_line_reassembled", func(t *testing.T) {
		workDir, _ := setupFakeCodexBin(t, "plan_partial_line")
		var events []agent.Event
		err := (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:    "partial",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
		}, collectEvents(&events))
		if err != nil {
			t.Fatalf("Run error = %v", err)
		}
		if collectDeltaText(events) != "Hello partial" || countEventType(events, agent.EventDone) != 1 {
			t.Fatalf("unexpected events: %+v", events)
		}
	})

	for _, scenario := range []string{
		"plan_malformed_json",
		"plan_premature_eof",
		"plan_wrong_turn_terminal",
		"plan_nonzero_after_completed",
		"plan_turn_failed",
	} {
		t.Run(scenario, func(t *testing.T) {
			workDir, tracePath := setupFakeCodexBin(t, scenario)
			var events []agent.Event
			err := (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "fail case",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
			if err == nil {
				t.Fatalf("scenario %s expected error, got nil", scenario)
			}
			if countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) == 0 {
				t.Fatalf("scenario %s unexpected events: %+v", scenario, events)
			}
			entries := readFakeTrace(t, tracePath)
			if entries[0].Kind != "start" || !slices.Equal(entries[0].Args, []string{"app-server"}) {
				t.Fatalf("scenario %s unexpected child args: %+v", scenario, entries[0])
			}
			if _, ok := findTraceMethod(entries, "turn/start"); !ok {
				t.Fatalf("scenario %s did not reach turn/start", scenario)
			}
		})
	}

	t.Run("ctx_cancel_sends_interrupt_and_cleans_child", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_hang_until_cancel")
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		var events []agent.Event
		err := (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt:    "hang",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
		}, collectEvents(&events))
		if err == nil {
			t.Fatal("expected cancellation error")
		}
		// 依 D5 契約：使用者 ctx 取消維持既有 exec 語意，不可發出 EventError 或 EventDone。
		if countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) != 0 {
			t.Fatalf("unexpected events on cancel: %+v", events)
		}
		entries := readFakeTrace(t, tracePath)
		intEntry, ok := findTraceMethod(entries, "turn/interrupt")
		if !ok {
			t.Fatalf("expected turn/interrupt before teardown; trace = %+v", entries)
		}
		var intID int64
		if len(bytes.TrimSpace(intEntry.ID)) == 0 || json.Unmarshal(intEntry.ID, &intID) != nil || intID <= 0 {
			t.Fatalf("expected turn/interrupt with numeric JSON-RPC id, got id=%q", string(intEntry.ID))
		}
	})
}

func TestAppServerDefaultSetterLifecycleAndGuards(t *testing.T) {
	t.Run("rejects_empty_session_id", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "setter_happy")
		err := (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
		})
		if err == nil {
			t.Fatal("expected error when SessionID is empty")
		}
		if _, errRead := readFakeTraceOrNil(tracePath); errRead == nil {
			t.Fatal("must not spawn child when SessionID is empty")
		}
	})

	t.Run("happy_no_turn_start_matches_notification", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "setter_happy")
		err := (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
			SessionID: "thr_setter_9",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{
				agent.ArgModel:  "gpt-5.4",
				agent.ArgEffort: "low",
			},
		})
		if err != nil {
			t.Fatalf("SetDefaultCollaborationMode error = %v", err)
		}
		entries := readFakeTrace(t, tracePath)
		if _, ok := findTraceMethod(entries, "turn/start"); ok {
			t.Fatal("setter must NEVER send turn/start")
		}
		if _, ok := findTraceMethod(entries, "thread/resume"); !ok {
			t.Fatal("setter must call thread/resume")
		}
		upd, ok := findTraceMethod(entries, "thread/settings/update")
		if !ok {
			t.Fatal("setter must call thread/settings/update")
		}
		var payload struct {
			Params struct {
				ThreadID          string `json:"threadId"`
				CollaborationMode struct {
					Mode     string         `json:"mode"`
					Settings map[string]any `json:"settings"`
				} `json:"collaborationMode"`
			} `json:"params"`
		}
		if err := json.Unmarshal(upd.Message, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Params.ThreadID != "thr_setter_9" || payload.Params.CollaborationMode.Mode != "default" {
			t.Fatalf("unexpected update params: %+v", payload.Params)
		}
		if payload.Params.CollaborationMode.Settings["model"] != "gpt-5.4" || payload.Params.CollaborationMode.Settings["reasoning_effort"] != "low" {
			t.Fatalf("unexpected settings: %+v", payload.Params.CollaborationMode.Settings)
		}
		if dev, exists := payload.Params.CollaborationMode.Settings["developer_instructions"]; !exists || dev != nil {
			t.Fatalf("developer_instructions = (%v,%v), want explicit null", dev, exists)
		}
		if last := entries[len(entries)-1]; last.Kind != "exit" || last.ExitCode == nil || *last.ExitCode != 0 {
			t.Fatalf("expected clean exit 0, got %+v", last)
		}
	})

	for _, tc := range []struct {
		scenario   string
		timeout    time.Duration
		wantUpdate bool
	}{
		{scenario: "setter_wrong_thread_notify", timeout: 250 * time.Millisecond, wantUpdate: true},
		{scenario: "setter_wrong_mode_notify", timeout: 250 * time.Millisecond, wantUpdate: true},
		{scenario: "setter_rpc_error", timeout: 2 * time.Second, wantUpdate: true},
		{scenario: "setter_premature_eof", timeout: 2 * time.Second, wantUpdate: false},
		{scenario: "setter_nonzero_exit", timeout: 2 * time.Second, wantUpdate: true},
		{scenario: "setter_hang_until_cancel", timeout: 150 * time.Millisecond, wantUpdate: true},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			workDir, tracePath := setupFakeCodexBin(t, tc.scenario)
			ctx, cancel := context.WithTimeout(context.Background(), tc.timeout)
			defer cancel()
			err := (&Runner{}).SetDefaultCollaborationMode(ctx, agent.RunOptions{
				SessionID: "thr_setter_9",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
			})
			if err == nil {
				t.Fatalf("scenario %s expected error, got nil", tc.scenario)
			}
			entries := readFakeTrace(t, tracePath)
			if entries[0].Kind != "start" || !slices.Equal(entries[0].Args, []string{"app-server"}) {
				t.Fatalf("scenario %s unexpected child args: %+v", tc.scenario, entries[0])
			}
			if tc.wantUpdate {
				if _, ok := findTraceMethod(entries, "thread/settings/update"); !ok {
					t.Fatalf("scenario %s did not reach thread/settings/update", tc.scenario)
				}
			}
		})
	}
}

func readFakeTraceOrNil(tracePath string) ([]fakeTraceEntry, error) {
	if _, err := os.Stat(tracePath); err != nil {
		return nil, err
	}
	return nil, nil
}

func runWithinDeadline(d time.Duration, fn func()) bool {
	done := make(chan struct{})
	go func() {
		fn()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// D1 行為回歸：消費端離開後（ctx 取消或未支援請求提前失敗），子進程仍灌入 >64 幀時不得卡死。
func TestAppServerRevision2D1_CancelAndEarlyFailWhileStreaming(t *testing.T) {
	t.Run("cancel_while_streaming_over_64_frames", func(t *testing.T) {
		workDir, _ := setupFakeCodexBin(t, "plan_flood_until_killed")
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		var runErr error
		ok := runWithinDeadline(3*time.Second, func() {
			runErr = (&Runner{}).Run(ctx, agent.RunOptions{
				Prompt:    "flood cancel",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(agent.Event) {})
		})
		if !ok {
			t.Fatal("Run did not return within 3s after ctx cancel while child streamed >64 frames (deadlock)")
		}
		if runErr == nil {
			t.Fatal("expected cancellation error, got nil")
		}
	})

	t.Run("early_failure_while_streaming_over_64_frames", func(t *testing.T) {
		workDir, _ := setupFakeCodexBin(t, "plan_flood_after_request")
		var runErr error
		ok := runWithinDeadline(3*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "flood after request",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(agent.Event) {})
		})
		if !ok {
			t.Fatal("Run did not return within 3s after requestUserInput with >64 queued frames (deadlock)")
		}
		if runErr == nil {
			t.Fatal("expected unsupported request error, got nil")
		}
	})
}

// D2 行為回歸：turn/interrupt 必須是帶獨立數字 id 的 JSON-RPC request，且無回覆時仍有界收束。
func TestAppServerRevision2D2_TurnInterruptIsTypedRequest(t *testing.T) {
	t.Run("sends_typed_numeric_id_and_matching_params", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_interrupt_strict")
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		_ = (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt:    "interrupt strict",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
		}, func(agent.Event) {})

		entries := readFakeTrace(t, tracePath)
		intEntry, ok := findTraceMethod(entries, "turn/interrupt")
		if !ok {
			t.Fatalf("missing turn/interrupt in trace: %+v", entries)
		}
		trimmedID := bytes.TrimSpace(intEntry.ID)
		if len(trimmedID) == 0 || trimmedID[0] == '"' || bytes.Equal(trimmedID, []byte("null")) {
			t.Fatalf("turn/interrupt must carry numeric JSON-RPC id, got id=%q raw=%s", string(intEntry.ID), string(intEntry.Message))
		}
		var intID int64
		if err := json.Unmarshal(trimmedID, &intID); err != nil || intID <= 0 {
			t.Fatalf("invalid numeric turn/interrupt id %q: %v", string(intEntry.ID), err)
		}
		turnEntry, ok := findTraceMethod(entries, "turn/start")
		if !ok {
			t.Fatal("missing turn/start")
		}
		if bytes.Equal(bytes.TrimSpace(turnEntry.ID), trimmedID) {
			t.Fatalf("turn/interrupt reused turn/start id %s", string(trimmedID))
		}
		var payload struct {
			Params struct {
				ThreadID string `json:"threadId"`
				TurnID   string `json:"turnId"`
			} `json:"params"`
		}
		if err := json.Unmarshal(intEntry.Message, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Params.ThreadID != "thr_plan_new_1" || payload.Params.TurnID != "turn_plan_1" {
			t.Fatalf("unexpected turn/interrupt params: %+v", payload.Params)
		}
	})

	t.Run("ignores_missing_interrupt_reply_within_bounded_grace", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_interrupt_strict")
		t.Setenv(envFakeIgnoreInterrupt, "1")
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		ok := runWithinDeadline(3*time.Second, func() {
			_ = (&Runner{}).Run(ctx, agent.RunOptions{
				Prompt:    "interrupt timeout",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(agent.Event) {})
		})
		if !ok {
			t.Fatal("Run hung when child ignored turn/interrupt")
		}
		entries := readFakeTrace(t, tracePath)
		intEntry, ok := findTraceMethod(entries, "turn/interrupt")
		if !ok || len(bytes.TrimSpace(intEntry.ID)) == 0 {
			t.Fatalf("expected typed turn/interrupt request even on ignored reply: %+v", entries)
		}
	})
}

// D3 行為回歸：thread/resume 必須送 excludeTurns:true（Plan 與 Default setter），且不放寬違約大幀錯誤。
func TestAppServerRevision2D3_ThreadResumeExcludeTurns(t *testing.T) {
	assertResumeExcludeTurns := func(t *testing.T, tracePath string) {
		t.Helper()
		entries := readFakeTrace(t, tracePath)
		resEntry, ok := findTraceMethod(entries, "thread/resume")
		if !ok {
			t.Fatal("missing thread/resume")
		}
		var req struct {
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(resEntry.Message, &req); err != nil {
			t.Fatal(err)
		}
		val, exists := req.Params["excludeTurns"]
		if !exists || val != true {
			t.Fatalf("thread/resume excludeTurns = (%v, %v), want true; raw=%s", val, exists, string(resEntry.Message))
		}
	}

	t.Run("plan_resume_sets_exclude_turns", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_resume_exclude_turns_check")
		var events []agent.Event
		err := (&Runner{}).Run(context.Background(), agent.RunOptions{
			SessionID: "thr_hist_1",
			Prompt:    "resume check",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions", agent.ArgModel: "gpt-5.4"},
		}, collectEvents(&events))
		if err != nil {
			t.Fatalf("Plan resume failed: %v", err)
		}
		if countEventType(events, agent.EventDone) != 1 {
			t.Fatalf("expected 1 EventDone, got %+v", events)
		}
		assertResumeExcludeTurns(t, tracePath)
	})

	t.Run("setter_resume_sets_exclude_turns", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "setter_resume_exclude_turns_check")
		err := (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
			SessionID: "thr_hist_2",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
		})
		if err != nil {
			t.Fatalf("Setter failed: %v", err)
		}
		assertResumeExcludeTurns(t, tracePath)
	})

	t.Run("oversized_frame_still_fails_explicitly", func(t *testing.T) {
		workDir, _ := setupFakeCodexBin(t, "plan_oversized_frame")
		var events []agent.Event
		err := (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:    "oversized frame",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
		}, collectEvents(&events))
		if err == nil {
			t.Fatal("expected error for >4MB non-compliant frame")
		}
		if countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) == 0 {
			t.Fatalf("expected EventError and 0 EventDone, got %+v", events)
		}
	})
}

// D4 行為回歸：子進程送出終態或 Default 確認後立即退出時，不可因 Wait 搶關 pipe 或 select 選中 doneCh 遺失幀。
func TestAppServerRevision2D4_ImmediateExitAfterTerminalOrConfirm(t *testing.T) {
	t.Run("plan_immediate_exit_after_terminal", func(t *testing.T) {
		const runs = 20
		for i := 0; i < runs; i++ {
			workDir, _ := setupFakeCodexBin(t, "plan_exit_immediately")
			var events []agent.Event
			err := (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "immediate exit",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(ev agent.Event) {
				events = append(events, ev)
				// 讓 readLoop 先讀完尾端 turn/completed 並關閉 doneCh，驗證 select 不會誤捨棄已排隊事件。
				if ev.Type == agent.EventDelta {
					time.Sleep(10 * time.Millisecond)
				}
			})
			if err != nil {
				t.Fatalf("run %d failed: %v", i, err)
			}
			if countEventType(events, agent.EventDone) != 1 || collectDeltaText(events) != "tail" {
				t.Fatalf("run %d missing EventDone or tail delta: %+v", i, events)
			}
		}
	})

	t.Run("setter_immediate_exit_after_confirm", func(t *testing.T) {
		const runs = 20
		for i := 0; i < runs; i++ {
			workDir, _ := setupFakeCodexBin(t, "setter_exit_immediately")
			err := (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
				SessionID: "thr_imm_1",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
			})
			if err != nil {
				t.Fatalf("setter run %d failed: %v", i, err)
			}
		}
	})
}

// D5 行為回歸：使用者 ctx 取消維持 exec 語意（不發 EventError/EventDone），且 OnStart 只在成功啟動子進程時呼叫一次。
func TestAppServerRevision2D5_CancelSemanticsAndOnStartContract(t *testing.T) {
	t.Run("cancel_emits_no_error_and_no_done_and_calls_on_start_once", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_hang_until_cancel")
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		var events []agent.Event
		var onStartCalls atomic.Int32
		var startedPID atomic.Int64
		err := (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt:    "cancel check",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			OnStart: func(pid int) {
				onStartCalls.Add(1)
				startedPID.Store(int64(pid))
			},
		}, collectEvents(&events))
		if err == nil {
			t.Fatal("expected cancellation error")
		}
		if countEventType(events, agent.EventError) != 0 || countEventType(events, agent.EventDone) != 0 {
			t.Fatalf("ctx cancel must emit 0 EventError and 0 EventDone, got %+v", events)
		}
		if onStartCalls.Load() != 1 || startedPID.Load() <= 0 {
			t.Fatalf("expected OnStart once with pid>0, got calls=%d pid=%d", onStartCalls.Load(), startedPID.Load())
		}
		entries := readFakeTrace(t, tracePath)
		if int64(entries[0].PID) != startedPID.Load() {
			t.Fatalf("OnStart pid=%d != child trace pid=%d", startedPID.Load(), entries[0].PID)
		}
	})

	t.Run("on_start_once_on_happy_and_setter_and_zero_on_failures", func(t *testing.T) {
		// Happy path
		workDir, tracePath := setupFakeCodexBin(t, "plan_new_happy")
		var happyCalls atomic.Int32
		var happyPID atomic.Int64
		err := (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:    "happy",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			OnStart: func(pid int) {
				happyCalls.Add(1)
				happyPID.Store(int64(pid))
			},
		}, func(agent.Event) {})
		if err != nil {
			t.Fatalf("happy Run error = %v", err)
		}
		entries := readFakeTrace(t, tracePath)
		if happyCalls.Load() != 1 || happyPID.Load() != int64(entries[0].PID) {
			t.Fatalf("happy OnStart calls=%d pid=%d trace=%d", happyCalls.Load(), happyPID.Load(), entries[0].PID)
		}

		// Setter path
		workDir2, tracePath2 := setupFakeCodexBin(t, "setter_happy")
		var setterCalls atomic.Int32
		var setterPID atomic.Int64
		err = (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
			SessionID: "thr_s_onstart",
			WorkDir:   workDir2,
			ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
			OnStart: func(pid int) {
				setterCalls.Add(1)
				setterPID.Store(int64(pid))
			},
		})
		if err != nil {
			t.Fatalf("setter error = %v", err)
		}
		entries2 := readFakeTrace(t, tracePath2)
		if setterCalls.Load() != 1 || setterPID.Load() != int64(entries2[0].PID) {
			t.Fatalf("setter OnStart calls=%d pid=%d trace=%d", setterCalls.Load(), setterPID.Load(), entries2[0].PID)
		}

		// Invalid mode must not call OnStart
		var invalidCalls atomic.Int32
		var invalidEvents []agent.Event
		err = (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:    "bad mode",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "invalid_mode"},
			OnStart:   func(int) { invalidCalls.Add(1) },
		}, collectEvents(&invalidEvents))
		if err == nil || invalidCalls.Load() != 0 || countEventType(invalidEvents, agent.EventError) == 0 {
			t.Fatalf("invalid mode err=%v calls=%d events=%+v", err, invalidCalls.Load(), invalidEvents)
		}

		// Missing binary start failure must not call OnStart
		missingBin := filepath.Join(t.TempDir(), "nonexistent-codex-bin.exe")
		t.Setenv("CODEX_BIN", missingBin)
		var missingCalls atomic.Int32
		var missingEvents []agent.Event
		err = (&Runner{}).Run(context.Background(), agent.RunOptions{
			Prompt:    "missing bin",
			WorkDir:   workDir,
			ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			OnStart:   func(int) { missingCalls.Add(1) },
		}, collectEvents(&missingEvents))
		if err == nil || missingCalls.Load() != 0 || countEventType(missingEvents, agent.EventError) == 0 {
			t.Fatalf("missing bin err=%v calls=%d events=%+v", err, missingCalls.Load(), missingEvents)
		}
	})

	t.Run("protocol_and_eof_errors_still_emit_event_error", func(t *testing.T) {
		for _, scn := range []string{"plan_premature_eof", "plan_malformed_json"} {
			t.Run(scn, func(t *testing.T) {
				workDir, _ := setupFakeCodexBin(t, scn)
				var events []agent.Event
				err := (&Runner{}).Run(context.Background(), agent.RunOptions{
					Prompt:    "proto err",
					WorkDir:   workDir,
					ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
				}, collectEvents(&events))
				if err == nil || countEventType(events, agent.EventError) == 0 || countEventType(events, agent.EventDone) != 0 {
					t.Fatalf("scenario %s err=%v events=%+v", scn, err, events)
				}
			})
		}
	})
}

func registerOwnedGrandchildCleanup(t *testing.T, tracePath string) {
	t.Helper()
	t.Cleanup(func() {
		data, err := os.ReadFile(tracePath)
		if err != nil {
			return
		}
		seen := make(map[int]bool)
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var e fakeTraceEntry
			if json.Unmarshal([]byte(line), &e) != nil || e.PID <= 0 {
				continue
			}
			if e.Kind == "grandchild_spawned" || e.Kind == "grandchild_start" {
				if !seen[e.PID] {
					seen[e.PID] = true
					if p, err := os.FindProcess(e.PID); err == nil {
						_ = p.Kill()
						_, _ = p.Wait()
					}
				}
			}
		}
	})
}

func assertGrandchildAndChildExit(t *testing.T, tracePath string, wantChildExit int) {
	t.Helper()
	entries := readFakeTrace(t, tracePath)
	hasGrand := false
	childExited := false
	for _, e := range entries {
		if e.Kind == "grandchild_spawned" && e.PID > 0 {
			hasGrand = true
		}
		if e.Kind == "exit" && e.ExitCode != nil {
			childExited = true
			if *e.ExitCode != wantChildExit {
				t.Fatalf("direct child exit=%d, want %d (trace=%+v)", *e.ExitCode, wantChildExit, entries)
			}
		}
	}
	if !hasGrand {
		t.Fatalf("expected grandchild_spawned trace entry in %+v", entries)
	}
	if !childExited {
		t.Fatalf("expected direct child exit trace entry in %+v", entries)
	}
}

// N1 回歸：正常終態（turn/completed 或 thread/settings/updated）之後的大量尾端輸出不可導致誤判失敗或阻塞。
func TestAppServerRevision3N1_TrailingOutputAfterTerminal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count string
		size  string
	}{
		{name: "20x1kb", count: "20", size: "1024"},
		{name: "200x1kb", count: "200", size: "1024"},
	} {
		t.Run("plan_"+tc.name, func(t *testing.T) {
			const runs = 10
			for i := 0; i < runs; i++ {
				workDir, tracePath := setupFakeCodexBin(t, "plan_trailing")
				t.Setenv(envFakeTrailingCount, tc.count)
				t.Setenv(envFakeTrailingSize, tc.size)

				var events []agent.Event
				var runErr error
				ok := runWithinDeadline(4*time.Second, func() {
					runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
						Prompt:    "trailing output",
						WorkDir:   workDir,
						ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
					}, collectEvents(&events))
				})
				if !ok {
					t.Fatalf("run %d hung with trailing output %s", i, tc.name)
				}
				if runErr != nil {
					t.Fatalf("run %d failed with trailing output %s: %v", i, tc.name, runErr)
				}
				if countEventType(events, agent.EventDone) != 1 || countEventType(events, agent.EventError) != 0 {
					t.Fatalf("run %d events=%+v, want 1 EventDone and 0 EventError", i, events)
				}
				if got := collectDeltaText(events); got != "tail" {
					t.Fatalf("run %d delta=%q, want %q", i, got, "tail")
				}
				entries := readFakeTrace(t, tracePath)
				last := entries[len(entries)-1]
				if last.Kind != "exit" || last.ExitCode == nil || *last.ExitCode != 0 {
					t.Fatalf("run %d expected exit 0, got %+v", i, last)
				}
			}
		})

		t.Run("setter_"+tc.name, func(t *testing.T) {
			const runs = 10
			for i := 0; i < runs; i++ {
				workDir, tracePath := setupFakeCodexBin(t, "setter_trailing")
				t.Setenv(envFakeTrailingCount, tc.count)
				t.Setenv(envFakeTrailingSize, tc.size)

				var setErr error
				ok := runWithinDeadline(4*time.Second, func() {
					setErr = (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
						SessionID: "thr_n1_setter",
						WorkDir:   workDir,
						ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
					})
				})
				if !ok {
					t.Fatalf("setter run %d hung with trailing output %s", i, tc.name)
				}
				if setErr != nil {
					t.Fatalf("setter run %d failed with trailing output %s: %v", i, tc.name, setErr)
				}
				entries := readFakeTrace(t, tracePath)
				last := entries[len(entries)-1]
				if last.Kind != "exit" || last.ExitCode == nil || *last.ExitCode != 0 {
					t.Fatalf("setter run %d expected exit 0, got %+v", i, last)
				}
			}
		})
	}
}

// N2 回歸：孫程序只繼承 stdout 時，直接子進程結束或取消後必須有界收束且不洩漏 goroutine。
func TestAppServerRevision3N2_GrandchildHoldingStdout(t *testing.T) {
	t.Run("plan_after_terminal", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_after_terminal")
		registerOwnedGrandchildCleanup(t, tracePath)

		var events []agent.Event
		var runErr error
		start := time.Now()
		ok := runWithinDeadline(4*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "grandchild after terminal",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("Run hung waiting on grandchild stdout (elapsed=%s)", elapsed)
		}
		if runErr != nil {
			t.Fatalf("Run err=%v (elapsed=%s)", runErr, elapsed)
		}
		if countEventType(events, agent.EventDone) != 1 || countEventType(events, agent.EventError) != 0 {
			t.Fatalf("events=%+v, want 1 EventDone and 0 EventError", events)
		}
		if got := collectDeltaText(events); got != "tail" {
			t.Fatalf("delta=%q, want %q", got, "tail")
		}
		assertGrandchildAndChildExit(t, tracePath, 0)
	})

	t.Run("setter_after_confirm", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "setter_grandchild_stdout")
		registerOwnedGrandchildCleanup(t, tracePath)

		var setErr error
		start := time.Now()
		ok := runWithinDeadline(4*time.Second, func() {
			setErr = (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
				SessionID: "thr_n2_setter",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
			})
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("SetDefaultCollaborationMode hung waiting on grandchild stdout (elapsed=%s)", elapsed)
		}
		if setErr != nil {
			t.Fatalf("SetDefaultCollaborationMode err=%v (elapsed=%s)", setErr, elapsed)
		}
		assertGrandchildAndChildExit(t, tracePath, 0)
	})

	t.Run("plan_crash_mid_uncancelled", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_crash_mid")
		registerOwnedGrandchildCleanup(t, tracePath)

		var events []agent.Event
		var runErr error
		start := time.Now()
		ok := runWithinDeadline(4*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "grandchild crash mid",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("Run hung after direct child crashed while grandchild held stdout (elapsed=%s)", elapsed)
		}
		if runErr == nil {
			t.Fatal("expected error when direct child crashed")
		}
		if countEventType(events, agent.EventError) != 1 || countEventType(events, agent.EventDone) != 0 {
			t.Fatalf("events=%+v, want 1 EventError and 0 EventDone", events)
		}
		assertGrandchildAndChildExit(t, tracePath, 3)
	})

	t.Run("plan_crash_mid_cancelled", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_crash_mid")
		registerOwnedGrandchildCleanup(t, tracePath)

		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		var events []agent.Event
		var runErr error
		ok := runWithinDeadline(3*time.Second, func() {
			runErr = (&Runner{}).Run(ctx, agent.RunOptions{
				Prompt:    "grandchild crash mid cancel",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		if !ok {
			t.Fatal("Run hung on cancel after direct child crashed with grandchild holding stdout")
		}
		if runErr == nil {
			t.Fatal("expected non-nil error")
		}
		if countEventType(events, agent.EventDone) != 0 {
			t.Fatalf("unexpected EventDone: %+v", events)
		}
	})

	t.Run("plan_hang_alive_cancelled", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_hang_alive")
		registerOwnedGrandchildCleanup(t, tracePath)

		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		var events []agent.Event
		var runErr error
		ok := runWithinDeadline(3*time.Second, func() {
			runErr = (&Runner{}).Run(ctx, agent.RunOptions{
				Prompt:    "grandchild hang cancel",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		if !ok {
			t.Fatal("Run hung on cancel when grandchild held stdout")
		}
		if (!errors.Is(runErr, context.Canceled) && !errors.Is(runErr, context.DeadlineExceeded)) ||
			errors.Is(runErr, agent.ErrProcessCleanupUnconfirmed) {
			t.Fatalf("expected context cancel with confirmed process cleanup, got %v", runErr)
		}
		if countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) != 0 {
			t.Fatalf("cancel must emit 0 EventDone and 0 EventError, got %+v", events)
		}
	})

	t.Run("no_goroutine_leak_across_runs", func(t *testing.T) {
		runtime.GC()
		time.Sleep(50 * time.Millisecond)
		before := runtime.NumGoroutine()

		for i := 0; i < 4; i++ {
			workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_after_terminal")
			registerOwnedGrandchildCleanup(t, tracePath)
			var runErr error
			ok := runWithinDeadline(4*time.Second, func() {
				runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
					Prompt:    "goroutine leak check",
					WorkDir:   workDir,
					ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
				}, func(agent.Event) {})
			})
			if !ok || runErr != nil {
				t.Fatalf("iter %d ok=%v err=%v", i, ok, runErr)
			}
		}

		runtime.GC()
		time.Sleep(100 * time.Millisecond)
		after := runtime.NumGoroutine()
		if after > before+1 {
			t.Fatalf("goroutine leak detected: before=%d after=%d", before, after)
		}
	})

	t.Run("preserve_500_queued_deltas_and_error_probes", func(t *testing.T) {
		var want500 strings.Builder
		for i := 0; i < 500; i++ {
			fmt.Fprintf(&want500, "%d,", i)
		}

		for _, scn := range []string{"plan_500_deltas_immediate_exit", "plan_grandchild_500_deltas_then_terminal"} {
			t.Run(scn, func(t *testing.T) {
				runs := 10
				if scn == "plan_grandchild_500_deltas_then_terminal" {
					runs = 3
				}
				for i := 0; i < runs; i++ {
					workDir, tracePath := setupFakeCodexBin(t, scn)
					registerOwnedGrandchildCleanup(t, tracePath)
					var events []agent.Event
					var runErr error
					ok := runWithinDeadline(4*time.Second, func() {
						runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
							Prompt:    "500 deltas immediate exit",
							WorkDir:   workDir,
							ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
						}, func(ev agent.Event) {
							events = append(events, ev)
							if ev.Type == agent.EventDelta {
								time.Sleep(200 * time.Microsecond)
							}
						})
					})
					if !ok || runErr != nil {
						t.Fatalf("iter %d ok=%v err=%v", i, ok, runErr)
					}
					if countEventType(events, agent.EventDone) != 1 || countEventType(events, agent.EventError) != 0 {
						t.Fatalf("iter %d events=%+v", i, events)
					}
					if got := collectDeltaText(events); got != want500.String() {
						t.Fatalf("iter %d delta len=%d want=%d", i, len(got), want500.Len())
					}
				}
			})
		}

		t.Run("plan_3_deltas_exit5_immediate", func(t *testing.T) {
			workDir, _ := setupFakeCodexBin(t, "plan_3_deltas_exit5_immediate")
			var events []agent.Event
			err := (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "exit 5",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
			if err == nil || countEventType(events, agent.EventError) != 1 || countEventType(events, agent.EventDone) != 0 {
				t.Fatalf("expected exit 5 error with 1 EventError and 0 EventDone, got err=%v events=%+v", err, events)
			}
		})
	})
}

// N2-a 回歸：孫程序同時繼承 stdout 與 stderr 時，不得因 cmd.Stderr 非 nil 建立 copy goroutine 而在 WaitDelay 後誤判 ErrWaitDelay。
func TestAppServerRevision4N2a_GrandchildHoldingStderr(t *testing.T) {
	t.Run("plan_after_terminal", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_stdio_after_terminal")
		registerOwnedGrandchildCleanup(t, tracePath)

		var events []agent.Event
		var runErr error
		start := time.Now()
		ok := runWithinDeadline(3*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "grandchild stdio after terminal",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("Run hung waiting on grandchild stdio (elapsed=%s, err=%v)", elapsed, runErr)
		}
		if runErr != nil {
			t.Fatalf("Run err=%v (elapsed=%s)", runErr, elapsed)
		}
		if countEventType(events, agent.EventDone) != 1 || countEventType(events, agent.EventError) != 0 {
			t.Fatalf("events=%+v, want 1 EventDone and 0 EventError", events)
		}
		if got := collectDeltaText(events); got != "tail" {
			t.Fatalf("delta=%q, want %q", got, "tail")
		}
		assertGrandchildAndChildExit(t, tracePath, 0)
	})

	t.Run("setter_after_confirm", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "setter_grandchild_stdio")
		registerOwnedGrandchildCleanup(t, tracePath)

		var setErr error
		start := time.Now()
		ok := runWithinDeadline(3*time.Second, func() {
			setErr = (&Runner{}).SetDefaultCollaborationMode(context.Background(), agent.RunOptions{
				SessionID: "thr_n2a_setter",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgModel: "gpt-5.4"},
			})
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("SetDefaultCollaborationMode hung waiting on grandchild stdio (elapsed=%s, err=%v)", elapsed, setErr)
		}
		if setErr != nil {
			t.Fatalf("SetDefaultCollaborationMode err=%v (elapsed=%s)", setErr, elapsed)
		}
		assertGrandchildAndChildExit(t, tracePath, 0)
	})

	t.Run("plan_crash_mid_bounded", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_stdio_crash_mid")
		registerOwnedGrandchildCleanup(t, tracePath)

		var events []agent.Event
		var runErr error
		start := time.Now()
		ok := runWithinDeadline(3*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "grandchild stdio crash mid",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("Run exceeded 3s after child crash with grandchild stdio (elapsed=%s, err=%v)", elapsed, runErr)
		}
		if runErr == nil {
			t.Fatal("expected error when direct child crashed")
		}
		if countEventType(events, agent.EventError) != 1 || countEventType(events, agent.EventDone) != 0 {
			t.Fatalf("events=%+v, want 1 EventError and 0 EventDone", events)
		}
		assertGrandchildAndChildExit(t, tracePath, 3)
	})
}

// N3 回歸：消費端積壓期間（callback 單次停頓 2.5s）不可截斷子進程已送出之尾幀，同時保留噪音孤兒 stdout 的有界收束。
func TestAppServerRevision4N3_SlowConsumerBacklogDrain(t *testing.T) {
	var want500 strings.Builder
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&want500, "%d,", i)
	}

	for _, stallAt := range []int{405, 415, 425} {
		t.Run(fmt.Sprintf("slow_consumer_stall_2500ms_at_%d", stallAt), func(t *testing.T) {
			workDir, tracePath := setupFakeCodexBin(t, "plan_500_deltas_immediate_exit")
			var events []agent.Event
			var runErr error
			deltaCount := 0
			ok := runWithinDeadline(6*time.Second, func() {
				runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
					Prompt:    "slow consumer backlog",
					WorkDir:   workDir,
					ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
				}, func(ev agent.Event) {
					events = append(events, ev)
					if ev.Type == agent.EventDelta {
						deltaCount++
						if deltaCount == stallAt {
							time.Sleep(2500 * time.Millisecond)
						}
					}
				})
			})
			if !ok {
				t.Fatalf("Run hung on slow consumer at delta %d", stallAt)
			}
			if runErr != nil {
				t.Fatalf("Run err=%v (deltas=%d/500)", runErr, deltaCount)
			}
			if countEventType(events, agent.EventDone) != 1 || countEventType(events, agent.EventError) != 0 {
				t.Fatalf("events=%+v, want 1 EventDone and 0 EventError", events)
			}
			if got := collectDeltaText(events); got != want500.String() {
				t.Fatalf("delta len=%d want=%d (count=%d/500)", len(got), want500.Len(), deltaCount)
			}
			entries := readFakeTrace(t, tracePath)
			childExitOK := false
			for _, e := range entries {
				if e.Kind == "exit" && e.ExitCode != nil {
					if *e.ExitCode != 0 {
						t.Fatalf("expected child exit 0, got %d (entries=%+v)", *e.ExitCode, entries)
					}
					childExitOK = true
				}
			}
			if !childExitOK {
				t.Fatalf("missing child exit entry in %+v", entries)
			}
		})
	}

	t.Run("slow_consumer_with_grandchild_stdio_500_deltas", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_stdio_500_deltas_then_terminal")
		registerOwnedGrandchildCleanup(t, tracePath)
		var events []agent.Event
		var runErr error
		deltaCount := 0
		ok := runWithinDeadline(6*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "slow consumer with grandchild stdio",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(ev agent.Event) {
				events = append(events, ev)
				if ev.Type == agent.EventDelta {
					deltaCount++
					if deltaCount == 415 {
						time.Sleep(2500 * time.Millisecond)
					}
				}
			})
		})
		if !ok {
			t.Fatal("Run hung with slow consumer and grandchild stdio")
		}
		if runErr != nil {
			t.Fatalf("Run err=%v (deltas=%d/500)", runErr, deltaCount)
		}
		if countEventType(events, agent.EventDone) != 1 || countEventType(events, agent.EventError) != 0 {
			t.Fatalf("events=%+v, want 1 EventDone and 0 EventError", events)
		}
		if got := collectDeltaText(events); got != want500.String() {
			t.Fatalf("delta len=%d want=%d (count=%d/500)", len(got), want500.Len(), deltaCount)
		}
		assertGrandchildAndChildExit(t, tracePath, 0)
	})

	t.Run("noisy_orphan_grandchild_bounded_without_terminal", func(t *testing.T) {
		workDir, tracePath := setupFakeCodexBin(t, "plan_grandchild_noisy_crash_mid")
		registerOwnedGrandchildCleanup(t, tracePath)
		var events []agent.Event
		var runErr error
		start := time.Now()
		ok := runWithinDeadline(4*time.Second, func() {
			runErr = (&Runner{}).Run(context.Background(), agent.RunOptions{
				Prompt:    "noisy orphan grandchild",
				WorkDir:   workDir,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, collectEvents(&events))
		})
		elapsed := time.Since(start)
		if !ok {
			t.Fatalf("Run did not return within 4s with noisy orphan grandchild (elapsed=%s)", elapsed)
		}
		if runErr == nil {
			t.Fatal("expected error when direct child crashed with noisy orphan grandchild")
		}
		if countEventType(events, agent.EventError) != 1 || countEventType(events, agent.EventDone) != 0 {
			t.Fatalf("events=%+v, want 1 EventError and 0 EventDone", events)
		}
		assertGrandchildAndChildExit(t, tracePath, 3)
	})
}
