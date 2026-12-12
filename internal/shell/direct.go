package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
)

// DirectOptions 描述一次「不經 shell」的執行：可執行檔與引數陣列直接交給作業系統，
// 所以 args 內的 `; rm -rf ~` 只是一個字面引數。
type DirectOptions struct {
	Executable string
	Args       []string
	Dir        string
	Env        []string // 額外環境變數，格式 KEY=VALUE，疊在目前行程環境之上
	Stdin      []byte   // 非 nil 時餵入並補一個換行（給 sudo -S 這類逐行讀取的程式）
	Timeout    time.Duration
	MaxOutput  int // 每條輸出串流的位元組上限；<=0 表示不限
}

// DirectResult 是 RunDirect 的結果。
type DirectResult struct {
	Stdout, Stderr       string
	ExitCode             int
	TimedOut             bool
	StdoutCut, StderrCut bool
}

// capWriter 只保留前 max 位元組，其餘丟棄但持續吃掉，避免子行程因管線塞滿而卡住。
type capWriter struct {
	buf []byte
	max int
	cut bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.max > 0 {
		if room := w.max - len(w.buf); n > room {
			p, w.cut = p[:max(room, 0)], true
		}
	}
	w.buf = append(w.buf, p...)
	return n, nil
}

// RunDirect 直接執行 opts.Executable。逾時以 proc.KillTree 終止整棵行程樹並回 TimedOut。
// 錯誤文字只含可執行檔名與系統錯誤，不含環境變數或 stdin（它們可能是密文）。
func RunDirect(ctx context.Context, opts DirectOptions) (*DirectResult, error) {
	if strings.TrimSpace(opts.Executable) == "" {
		return nil, errors.New("可執行檔為空")
	}
	for i, kv := range opts.Env {
		if k, _, ok := strings.Cut(kv, "="); !ok || k == "" || strings.ContainsRune(kv, 0) {
			return nil, fmt.Errorf("第 %d 個環境變數格式錯誤", i)
		}
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	cmd := exec.Command(opts.Executable, opts.Args...)
	cmd.Dir = opts.Dir
	cmd.SysProcAttr = proc.SysProcAttr()
	cmd.Env = append(os.Environ(), opts.Env...)
	cmd.WaitDelay = 2 * time.Second // 孫行程握著管線不放時，Wait 不會無限等
	if opts.Stdin != nil {
		cmd.Stdin = io.MultiReader(bytes.NewReader(opts.Stdin), strings.NewReader("\n"))
	}
	out, errw := &capWriter{max: opts.MaxOutput}, &capWriter{max: opts.MaxOutput}
	cmd.Stdout, cmd.Stderr = out, errw

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("無法啟動 %s: %w", filepath.Base(opts.Executable), startCause(err))
	}
	done := make(chan struct{})
	timedOut := make(chan bool, 1)
	go func() {
		select {
		case <-ctx.Done():
			_ = proc.KillTree(cmd.Process.Pid)
			timedOut <- true
		case <-done:
			timedOut <- false
		}
	}()
	err := cmd.Wait()
	close(done)

	res := &DirectResult{
		Stdout: string(out.buf), Stderr: string(errw.buf),
		StdoutCut: out.cut, StderrCut: errw.cut,
		TimedOut: <-timedOut,
	}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
	case res.TimedOut:
		res.ExitCode = -1
	default:
		return res, fmt.Errorf("執行失敗: %w", err)
	}
	return res, nil
}

// startCause 取出系統層原因，丟掉 *exec.Error / *fs.PathError 帶的完整路徑以外的內容。
func startCause(err error) error {
	var ee *exec.Error
	if errors.As(err, &ee) {
		return ee.Err
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
