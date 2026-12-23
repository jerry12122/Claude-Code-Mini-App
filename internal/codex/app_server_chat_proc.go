package codex

import (
	"fmt"
	"os"
	"os/exec"
	"sync"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
)

// startChatAppServerClient 啟動一般聊天用的短命 app-server。
// Plan 問答仍走可驗證程序樹的 startAppServerClient；一般聊天沿用其他 runner 的 KillTree 收束，
// 這樣沒有 Plan 程序樹檢查的平台也能開 Codex 會話。
func startChatAppServerClient(binPath, workDir string, env []string, onStart func(pid int)) (*appServerClient, error) {
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("codex app-server stdin pipe: %w", err)
	}
	defer stdinR.Close()
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinW.Close()
		return nil, fmt.Errorf("codex app-server stdout pipe: %w", err)
	}
	process, err := startPortableAppServerProcess(binPath, workDir, env, stdinR, stdoutW)
	_ = stdoutW.Close()
	if err != nil {
		_ = stdinW.Close()
		_ = stdoutR.Close()
		return nil, fmt.Errorf("codex app-server 無法啟動: %w", err)
	}
	if onStart != nil {
		onStart(process.pid)
	}
	c := &appServerClient{
		process:  process,
		stdin:    stdinW,
		stdoutR:  stdoutR,
		pending:  make(map[string]chan rpcMessage),
		eventsCh: make(chan rpcMessage, 64),
		doneCh:   make(chan struct{}),
		stopCh:   make(chan struct{}),
		waitDone: make(chan struct{}),
		reapDone: make(chan struct{}),
	}
	go c.readLoopWrap()
	go c.waitProcessLoop()
	return c, nil
}

func startPortableAppServerProcess(binPath, cwd string, env []string, stdin, stdout *os.File) (appServerProcess, error) {
	cmd := exec.Command(binPath, "app-server")
	cmd.Dir = cwd
	cmd.Env = env
	if env == nil {
		cmd.Env = codexEnv(nil)
	}
	cmd.SysProcAttr = proc.SysProcAttr()
	cmd.Stdin, cmd.Stdout = stdin, stdout
	if err := cmd.Start(); err != nil {
		return appServerProcess{}, err
	}
	pid := cmd.Process.Pid
	var waitErr error
	waitDone := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(waitDone)
	}()
	stop := sync.OnceValue(func() error {
		if cmd.Process == nil {
			return nil
		}
		return proc.KillTree(pid)
	})
	return appServerProcess{
		pid: pid,
		wait: func() error {
			<-waitDone
			return waitErr
		},
		stop: stop,
		finish: func() error {
			select {
			case <-waitDone:
				return nil
			default:
				return stop()
			}
		},
	}, nil
}
