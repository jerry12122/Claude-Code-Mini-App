package ws

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/shell"
)

const shellAllowOncePending = `{"line":"echo allow-once","cmd":"echo"}`

// installCancellableShellStub 讓測試能觀察指令是否被取消；有閘門時等到放行或 ctx 取消。
func installCancellableShellStub(t *testing.T) {
	t.Helper()
	prev := runShellCommand
	runShellCommand = func(ctx context.Context, opts shell.RunOptions, cb func(shell.Event)) error {
		admHit("shell:" + opts.Command)
		if g, ok := admGates.Load(opts.Command); ok {
			select {
			case <-g.(chan struct{}):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		cb(shell.Event{Type: shell.EventDone, ExitCode: 0})
		return nil
	}
	t.Cleanup(func() { runShellCommand = prev })
}

func seedShellPending(t *testing.T, database *db.DB, sid, pending string) {
	t.Helper()
	if err := database.UpdateShellPending(sid, pending); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateSessionStatus(sid, db.SessionStatusAwaitingShellConfirm); err != nil {
		t.Fatal(err)
	}
}

func shellMessages(t *testing.T, database *db.DB, sid string) []*db.Message {
	t.Helper()
	msgs, err := database.ListMessages(sid)
	if err != nil {
		t.Fatal(err)
	}
	var out []*db.Message
	for _, m := range msgs {
		if m.Role == db.RoleShell {
			out = append(out, m)
		}
	}
	return out
}

func assertShellRanOnce(t *testing.T, database *db.DB, sid, command string) {
	t.Helper()
	waitFor(t, "shell finished once", func() bool {
		return admHitCount("shell:"+command) == 1 && !shellTaskActive(sid)
	})
	if n := admHitCount("shell:" + command); n != 1 {
		t.Fatalf("指令應只啟動一次，實際 %d", n)
	}
	s, err := database.GetSession(sid)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(s.ShellPending) != "" {
		t.Fatalf("完成後不應留下待確認，實際 %q", s.ShellPending)
	}
	shellMsgs := shellMessages(t, database, sid)
	if len(shellMsgs) != 1 {
		t.Fatalf("應只有一則 Shell 結果，實際 %d", len(shellMsgs))
	}
	content := shellMsgs[0].Content
	if strings.Contains(content, "[interrupted]") || strings.Contains(content, "（已中止）") || strings.Contains(content, "[exit -1]") {
		t.Fatalf("指令不應被中止，內容 %q", content)
	}
	if !strings.Contains(content, "[exit 0]") {
		t.Fatalf("指令應以 exit 0 結束，內容 %q", content)
	}
}

func TestShellAllowOnceDuplicateRequests(t *testing.T) {
	admResetHits()

	t.Run("sequential double allow runs once", func(t *testing.T) {
		admResetHits()
		database, wsURL := startAdmServer(t, ShellOpts{Enabled: true})
		installCancellableShellStub(t)
		sid := admSession(t, database, "fakeadm", "default")
		seedShellPending(t, database, sid, shellAllowOncePending)
		c := admDial(t, wsURL(sid))
		c.mustSend(map[string]any{"type": "shell_allow_once"})
		c.mustSend(map[string]any{"type": "shell_allow_once"})
		assertShellRanOnce(t, database, sid, "echo allow-once")
	})

	t.Run("two connections allow once", func(t *testing.T) {
		admResetHits()
		database, wsURL := startAdmServer(t, ShellOpts{Enabled: true})
		installCancellableShellStub(t)
		sid := admSession(t, database, "fakeadm", "default")
		seedShellPending(t, database, sid, shellAllowOncePending)
		c1 := admDial(t, wsURL(sid))
		c2 := admDial(t, wsURL(sid))
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			c1.mustSend(map[string]any{"type": "shell_allow_once"})
		}()
		go func() {
			defer wg.Done()
			<-start
			c2.mustSend(map[string]any{"type": "shell_allow_once"})
		}()
		close(start)
		wg.Wait()
		assertShellRanOnce(t, database, sid, "echo allow-once")
	})

	t.Run("remember workdir runs and records once", func(t *testing.T) {
		admResetHits()
		database, wsURL := startAdmServer(t, ShellOpts{Enabled: true})
		installCancellableShellStub(t)
		sid := admSession(t, database, "fakeadm", "default")
		seedShellPending(t, database, sid, shellAllowOncePending)
		c := admDial(t, wsURL(sid))
		c.mustSend(map[string]any{"type": "shell_allow_remember_workdir"})
		c.mustSend(map[string]any{"type": "shell_allow_remember_workdir"})
		assertShellRanOnce(t, database, sid, "echo allow-once")
		sess, err := database.GetSession(sid)
		if err != nil {
			t.Fatal(err)
		}
		workDir, err := filepath.Abs(sess.WorkDir)
		if err != nil {
			t.Fatal(err)
		}
		cmds, err := database.ListShellCommandsForWorkDirKey(workDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmds) != 1 || cmds[0] != "echo" {
			t.Fatalf("應只記住一次 echo，實際 %v", cmds)
		}
	})

	t.Run("allow or deny without pending leaves running command", func(t *testing.T) {
		admResetHits()
		database, wsURL := startAdmServer(t, ShellOpts{Enabled: true})
		installCancellableShellStub(t)
		sid := admSession(t, database, "fakeadm", "default")
		seedShellPending(t, database, sid, shellAllowOncePending)
		release := admHold(t, "echo allow-once")
		c := admDial(t, wsURL(sid))
		c.mustSend(map[string]any{"type": "shell_allow_once"})
		waitFor(t, "shell started", func() bool {
			return admHitCount("shell:echo allow-once") == 1 && shellTaskActive(sid)
		})
		before, err := database.GetSession(sid)
		if err != nil {
			t.Fatal(err)
		}
		c.mustSend(map[string]any{"type": "shell_allow_once"})
		c.mustSend(map[string]any{"type": "shell_deny"})
		deadline := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(deadline) {
			if !shellTaskActive(sid) {
				t.Fatal("沒有待確認時的允許／拒絕不應取消正在跑的指令")
			}
			time.Sleep(20 * time.Millisecond)
		}
		after, err := database.GetSession(sid)
		if err != nil {
			t.Fatal(err)
		}
		if after.Status != before.Status {
			t.Fatalf("沒有待確認時狀態不應改變，之前 %s 之後 %s", before.Status, after.Status)
		}
		if n := admHitCount("shell:echo allow-once"); n != 1 {
			t.Fatalf("指令應仍只啟動一次，實際 %d", n)
		}
		release()
		assertShellRanOnce(t, database, sid, "echo allow-once")
	})

	t.Run("deny without pending is ignored", func(t *testing.T) {
		admResetHits()
		database, wsURL := startAdmServer(t, ShellOpts{Enabled: true})
		installCancellableShellStub(t)
		sid := admSession(t, database, "fakeadm", "default")
		if err := database.UpdateSessionStatus(sid, db.SessionStatusIdle); err != nil {
			t.Fatal(err)
		}
		c := admDial(t, wsURL(sid))
		c.mustSend(map[string]any{"type": "shell_deny"})
		time.Sleep(150 * time.Millisecond)
		s, err := database.GetSession(sid)
		if err != nil {
			t.Fatal(err)
		}
		if s.Status != db.SessionStatusIdle {
			t.Fatalf("沒有待確認時拒絕不應改狀態，實際 %s", s.Status)
		}
		if n := admHitCount("shell:echo allow-once"); n != 0 {
			t.Fatalf("沒有待確認時不應啟動指令，實際 %d", n)
		}
	})
}
