//go:build windows

package codex

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAppServerEarlyDescendant(t *testing.T) {
	cwd, trace := setupFakeCodexBin(t, "plan_early_descendant")
	registerOwnedGrandchildCleanup(t, trace)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var events []agent.Event
	err := (&Runner{}).Run(ctx, agent.RunOptions{WorkDir: cwd, Prompt: "early", ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"}}, collectEvents(&events))
	if err != nil || countEventType(events, agent.EventDone) != 1 {
		t.Fatalf("turn failed: %v", err)
	}
	assertOwnedDescendantExited(t, trace)
}

func TestAppServerJobAssignmentFailureNeverStarts(t *testing.T) {
	cwd, trace := setupFakeCodexBin(t, "plan_early_descendant")
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(job)
	// JOB_OBJECT_SET_ATTRIBUTES 允許準備上限，刻意省略 JOB_OBJECT_ASSIGN_PROCESS。
	const setAttributes = 0x0002
	var restricted windows.Handle
	current := windows.CurrentProcess()
	if err := windows.DuplicateHandle(current, job, current, &restricted, setAttributes, false, 0); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(restricted)
	if err := setAppServerJobLimit(restricted, appServerJobLimit); err != nil {
		t.Fatalf("fixture did not reach the creation-time assignment gate: %v", err)
	}
	stdin, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	defer stdinW.Close()
	stdoutR, stdout, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdoutR.Close()
	defer stdout.Close()
	if p, err := launchAppServerInJob(os.Getenv("CODEX_BIN"), cwd, nil, stdin, stdout, restricted); err == nil {
		_ = p.stop()
		_ = p.wait()
		t.Fatal("creation succeeded without Job assignment right")
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatalf("fake executable was started: %v", err)
	}
}

func TestAppServerJobCloseOnce(t *testing.T) {
	cwd, trace := setupFakeCodexBin(t, "plan_early_descendant")
	registerOwnedGrandchildCleanup(t, trace)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdinW, err := os.Pipe()
	if err != nil {
		_ = windows.CloseHandle(job)
		t.Fatal(err)
	}
	defer stdin.Close()
	defer stdinW.Close()
	stdoutR, stdout, err := os.Pipe()
	if err != nil {
		_ = windows.CloseHandle(job)
		t.Fatal(err)
	}
	defer stdoutR.Close()
	defer stdout.Close()
	process, err := launchAppServerInJob(os.Getenv("CODEX_BIN"), cwd, nil, stdin, stdout, job)
	if err != nil {
		_ = windows.CloseHandle(job)
		t.Fatal(err)
	}
	if err := process.stop(); err != nil {
		t.Error(err)
	}
	_ = process.wait()
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)), nil); !errors.Is(err, windows.ERROR_INVALID_HANDLE) {
		t.Fatalf("Job handle remained open: %v", err)
	}
	if err := process.finish(); err != nil {
		t.Fatalf("finish attempted to close Job again: %v", err)
	}
}

func TestAppServerCleanupFault(t *testing.T) {
	fault := os.Getenv("APP_SERVER_FIXTURE_FAULT")
	if fault == "" {
		t.Skip("需要隔離 overlay 注入")
	}
	for _, scenario := range []string{"plan_early_descendant", "plan_malformed_json", "plan_grandchild_hang_alive", "setter_premature_eof", "setter_grandchild_stdout"} {
		t.Run(scenario, func(t *testing.T) {
			if fault == "denied" && scenario != "plan_early_descendant" {
				t.Skip("拒權與後代收束由 early descendant 驗證")
			}
			cwd, trace := setupFakeCodexBin(t, scenario)
			registerOwnedGrandchildCleanup(t, trace)
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			opts := agent.RunOptions{WorkDir: cwd, Prompt: "fault injection", ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"}}
			var events []agent.Event
			var err error
			if strings.HasPrefix(scenario, "setter_") {
				opts.SessionID = "fixture-thread"
				err = (&Runner{}).SetDefaultCollaborationMode(ctx, opts)
			} else {
				err = (&Runner{}).Run(ctx, opts, func(e agent.Event) {
					events = append(events, e)
					if e.Type == agent.EventDelta && e.Text == "alive" {
						cancel()
					}
				})
			}
			if scenario == "plan_early_descendant" || scenario == "plan_grandchild_hang_alive" || scenario == "setter_grandchild_stdout" {
				if fault == "denied" {
					// 測試擁有額外的觀測權限，確認即使產品無法證明，Job 仍已終止後代。
					assertOwnedDescendantExit(t, trace, 1000)
				} else {
					assertOwnedDescendantExited(t, trace)
				}
			}
			if err == nil || !errors.Is(err, agent.ErrProcessCleanupUnconfirmed) {
				t.Fatalf("cleanup failure was lost: %v", err)
			}
			if fault == "denied" && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				t.Fatalf("original Windows error was lost: %v", err)
			}
			if fault == "cleanup" && !strings.Contains(err.Error(), "fixture cleanup failure") {
				t.Fatalf("original cleanup failure was lost: %v", err)
			}
			if scenario == "plan_grandchild_hang_alive" && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation was lost: %v", err)
			}
			if scenario == "plan_malformed_json" && !strings.Contains(err.Error(), "malformed JSON-RPC") {
				t.Fatalf("original error was lost: %v", err)
			}
			if !strings.HasPrefix(scenario, "setter_") && (countEventType(events, agent.EventDone) != 0 || countEventType(events, agent.EventError) != 1) {
				t.Fatalf("expected one error and no success: %v", events)
			}
		})
	}
}

func assertOwnedDescendantExited(t *testing.T, trace string) {
	t.Helper()
	assertOwnedDescendantExit(t, trace, 0)
}

func assertOwnedDescendantExit(t *testing.T, trace string, waitMS uint32) {
	t.Helper()
	for _, event := range readFakeTrace(t, trace) {
		if event.Kind != "grandchild_spawned" {
			continue
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(event.PID))
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		state, err := windows.WaitForSingleObject(h, waitMS)
		if state != windows.WAIT_OBJECT_0 || err != nil {
			t.Fatalf("owned descendant %d is still live: status=%d err=%v", event.PID, state, err)
		}
		return
	}
	t.Fatal("fake did not create its descendant")
}
