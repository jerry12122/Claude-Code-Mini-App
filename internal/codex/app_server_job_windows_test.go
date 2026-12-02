//go:build windows

package codex

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestAppServerWindowsReapsDescendantsBeforeReturn(t *testing.T) {
	for _, name := range []string{"normal", "cancel", "timeout"} {
		t.Run(name, func(t *testing.T) {
			scenario := "plan_grandchild_after_terminal"
			if name != "normal" {
				scenario = "plan_grandchild_hang_alive"
			}
			cwd, trace := setupFakeCodexBin(t, scenario)
			registerOwnedGrandchildCleanup(t, trace)
			ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
			defer cancel()
			var events []agent.Event
			err := (&Runner{}).Run(ctx, agent.RunOptions{
				WorkDir: cwd, Prompt: "synthetic tree ownership", ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
			}, func(event agent.Event) {
				events = append(events, event)
				if name == "cancel" && event.Type == agent.EventDelta && event.Text == "alive" {
					cancel()
				}
			})
			if name == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("expected a cancelled turn: %v", err)
			}
			if name == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected turn deadline: %v", err)
			}
			if (name == "normal") != (err == nil) {
				t.Fatalf("unexpected exit: %v", err)
			}
			for _, event := range readFakeTrace(t, trace) {
				if event.Kind != "grandchild_spawned" {
					continue
				}
				p, openErr := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(event.PID))
				if openErr == windows.ERROR_INVALID_PARAMETER {
					return
				}
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer windows.CloseHandle(p)
				status, waitErr := windows.WaitForSingleObject(p, 0)
				if waitErr != nil || status != windows.WAIT_OBJECT_0 {
					t.Fatalf("owned grandchild %d alive after Run returned: status=%d err=%v", event.PID, status, waitErr)
				}
				return
			}
			t.Fatal("fixture did not start grandchild")
		})
	}
}
