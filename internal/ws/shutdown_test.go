package ws

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
)

// startFakeWork 模擬一個登記中的回合：goroutine 持有工作 token，直到 context 被取消才收尾。
func startFakeWork(t *testing.T, sid string, msgID int64, register func(string, context.CancelFunc, int64)) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	register(sid, cancel, msgID)
	release := holdWork()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer release()
		<-ctx.Done()
	}()
	return finished
}

func TestStopAllWorkCancelsTasksAndWaits(t *testing.T) {
	agentDone := startFakeWork(t, "stop-all-agent", 1, taskStart)
	shellDone := startFakeWork(t, "stop-all-shell", 2, shellTaskStart)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := StopAllWork(ctx); err != nil {
		t.Fatalf("StopAllWork: %v", err)
	}
	for name, ch := range map[string]<-chan struct{}{"agent": agentDone, "shell": shellDone} {
		select {
		case <-ch:
		default:
			t.Fatalf("%s 任務應在 StopAllWork 返回前收尾", name)
		}
	}
	if taskIsActive("stop-all-agent") || shellTaskActive("stop-all-shell") {
		t.Fatal("任務登記應已清除")
	}
	if release, err := admitWork(); err != nil {
		t.Fatalf("StopAllWork 結束後應恢復接受新工作: %v", err)
	} else {
		release()
	}
}

func TestStopAllWorkTimesOutAndKeepsMaintenance(t *testing.T) {
	// 模擬桌面更新已取得維護權。
	gate.mu.Lock()
	gate.maint = true
	gate.mu.Unlock()
	t.Cleanup(func() {
		gate.mu.Lock()
		gate.maint = false
		gate.mu.Unlock()
	})

	// 不會因取消而結束的工作：關閉流程只能等到逾時。
	stuck := holdWork()
	defer stuck()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := StopAllWork(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("StopAllWork 應回報逾時，得到 %v", err)
	}
	if _, err := admitWork(); !errors.Is(err, errUpdateInProgress) {
		t.Fatalf("呼叫前已在維護中，StopAllWork 不該放掉維護權，admitWork 得到 %v", err)
	}
}

// 真的子程序：取消任務要透過 cmd.Cancel → proc.KillTree 讓它結束，StopAllWork 才會返回。
func TestStopAllWorkKillsChildProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用 sleep 當子程序，只在類 Unix 執行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "sleep", "30")
	cmd.SysProcAttr = proc.SysProcAttr()
	cmd.Cancel = func() error { return proc.KillTree(cmd.Process.Pid) }
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start sleep: %v", err)
	}
	taskStart("stop-all-child", cancel, 3)
	release := holdWork()
	exited := make(chan error, 1)
	go func() {
		defer release()
		exited <- cmd.Wait()
	}()

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	if err := StopAllWork(stopCtx); err != nil {
		t.Fatalf("StopAllWork: %v", err)
	}
	select {
	case err := <-exited:
		if err == nil {
			t.Fatal("sleep 應被終止而非正常結束")
		}
	default:
		t.Fatal("StopAllWork 返回時子程序應已結束")
	}
}
