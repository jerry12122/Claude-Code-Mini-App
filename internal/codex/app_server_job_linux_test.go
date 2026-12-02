//go:build linux

package codex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAppServerLinuxOwnedGroup(t *testing.T) {
	for _, tc := range []struct {
		scenario string
		cancelAt agent.EventType
		timeout  bool
	}{
		{scenario: "plan_grandchild_after_terminal"},
		{scenario: "plan_grandchild_crash_mid"},
		{scenario: "plan_grandchild_hang_alive", cancelAt: agent.EventDelta},
		{scenario: "plan_grandchild_hang_alive", timeout: true},
	} {
		t.Run(fmt.Sprintf("%s/%t", tc.scenario, tc.timeout), func(t *testing.T) {
			cwd, trace := setupFakeCodexBin(t, tc.scenario)
			registerOwnedGrandchildCleanup(t, trace)
			ctx := context.Background()
			var cancel context.CancelFunc
			if tc.timeout {
				ctx, cancel = context.WithTimeout(ctx, 220*time.Millisecond)
				t.Setenv(envFakeIgnoreInterrupt, "1")
			} else {
				ctx, cancel = context.WithCancel(ctx)
			}
			defer cancel()
			var done int
			start := time.Now()
			err := (&Runner{}).Run(ctx, agent.RunOptions{
				Prompt: "synthetic group", WorkDir: cwd,
				ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(e agent.Event) {
				if e.Type == tc.cancelAt && tc.cancelAt != "" {
					cancel()
				}
				if e.Type == agent.EventDone {
					done++
				}
			})
			if tc.scenario == "plan_grandchild_after_terminal" {
				if err != nil || done != 1 {
					t.Fatalf("normal completion: done=%d err=%v", done, err)
				}
			} else if done != 0 || err == nil {
				t.Fatalf("unsuccessful turn: done=%d err=%v", done, err)
			}
			if time.Since(start) > 4*time.Second || errors.Is(err, agent.ErrProcessCleanupUnconfirmed) {
				t.Fatalf("bounded cleanup failed: %v", err)
			}
			var pid int
			for _, e := range readFakeTrace(t, trace) {
				if e.Kind == "grandchild_spawned" {
					pid = e.PID
				}
			}
			if pid == 0 {
				t.Fatal("missing owned descendant")
			}
			stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
			if err == nil && !strings.HasPrefix(string(stat[strings.LastIndexByte(string(stat), ')')+1:]), " Z ") && !strings.HasPrefix(string(stat[strings.LastIndexByte(string(stat), ')')+1:]), " X ") {
				t.Fatalf("owned descendant %d still running after Run", pid)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			t.Logf("pid=%d, owned_live=0, elapsed=%v", pid, time.Since(start))
		})
	}
}
