package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// TestMain：FAKE_CLAUDE_PIPE 有值時，這個測試執行檔自己扮演 claude CLI。
// 用 re-exec 而不是另外 go build，Windows CI 也能直接跑到管線卡住的情境。
func TestMain(m *testing.M) {
	if mode := os.Getenv("FAKE_CLAUDE_PIPE"); mode != "" {
		os.Exit(runFakeClaudePipe(mode))
	}
	os.Exit(m.Run())
}

func runFakeClaudePipe(mode string) int {
	write := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = os.Stdout.Write(append(b, '\n'))
	}
	if mode == "silent" {
		time.Sleep(400 * time.Millisecond)
		return 0
	}
	write(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-pipe"})
	switch mode {
	case "flood":
		// 先把 stdout 塞過管線緩衝，再讀 stdin。miniapp 若先寫完 prompt 才讀，兩邊會互相等。
		pad := strings.Repeat("x", 200*1024)
		write(map[string]any{
			"type": "stream_event",
			"event": map[string]any{
				"type":  "content_block_delta",
				"delta": map[string]string{"type": "text_delta", "text": pad},
			},
		})
	case "delay":
		time.Sleep(3 * time.Second)
	default:
		return 2
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	var texts []string
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg struct {
			Type    string `json:"type"`
			UUID    string `json:"uuid"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &msg) != nil || msg.Type != "user" {
			continue
		}
		texts = append(texts, msg.Message.Content)
		write(map[string]any{"type": "user", "uuid": msg.UUID, "message": map[string]any{"role": "user", "content": msg.Message.Content}})
		write(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": "ok"}}})
		write(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": strings.Join(texts, " | "), "session_id": "fake-pipe"})
		if os.Getenv("FAKE_CLAUDE_PIPE_ONCE") == "1" || len(texts) >= 2 {
			return 0
		}
	}
	if err := sc.Err(); err != nil && err != io.EOF {
		return 1
	}
	return 0
}

func installFakeClaudePipe(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "claude"
	if runtime.GOOS == "windows" {
		name = "claude.exe"
	}
	bin := filepath.Join(dir, name)
	if err := os.WriteFile(bin, body, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CLAUDE_PIPE", mode)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func largePrompt() string {
	// 1 MB：大於 Windows（約 4 KB）與 Linux（64 KB）的管線緩衝。
	return strings.Repeat("P", 1024*1024)
}

func runPipeCase(t *testing.T, mode string, steer bool) {
	t.Helper()
	installFakeClaudePipe(t, mode)
	t.Setenv("FAKE_CLAUDE_PIPE_ONCE", "1")

	var steerCh chan agent.SteerRequest
	if steer {
		steerCh = make(chan agent.SteerRequest, 1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	done := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		done <- (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt: largePrompt(),
			Steer:  steerCh,
			OnStart: func(int) {
				close(started)
			},
			ExtraArgs: map[string]string{agent.ArgPermissionMode: "bypassPermissions"},
		}, func(agent.Event) {})
	}()

	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("子程序沒有啟動")
	}

	if steer {
		ack := make(chan error, 1)
		select {
		case steerCh <- agent.SteerRequest{Text: "插一句", Ack: ack}:
		case <-ctx.Done():
			t.Fatal("插話送不進 runner")
		}
		select {
		case err := <-ack:
			// 第一則還沒寫完時應立刻失敗；寫完後應成功。兩種都算在逾時內得到結果。
			if err != nil && !strings.Contains(err.Error(), "排隊") && !strings.Contains(err.Error(), "尚未") && !strings.Contains(err.Error(), "stdin") {
				t.Logf("插話結果: %v", err)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("插話在逾時內沒有得到結果")
		}
		close(steerCh)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("假 CLI 沒有在時限內結束（修正前會卡在寫 prompt）")
	}
}

func TestRunFloodStdoutBeforeStdinLargePrompt(t *testing.T) {
	runPipeCase(t, "flood", false)
}

func TestRunDelayStdinLargePrompt(t *testing.T) {
	runPipeCase(t, "delay", false)
}

func TestRunFloodStdoutSteerGetsResult(t *testing.T) {
	runPipeCase(t, "flood", true)
}

func TestRunDelayStdinSteerGetsResult(t *testing.T) {
	runPipeCase(t, "delay", true)
}

func TestRunNoOutputWarnsWithoutStopping(t *testing.T) {
	old := noOutputWarnAfter
	noOutputWarnAfter = 80 * time.Millisecond
	t.Cleanup(func() { noOutputWarnAfter = old })
	installFakeClaudePipe(t, "silent")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt:    "hi",
			ExtraArgs: map[string]string{agent.ArgPermissionMode: "bypassPermissions"},
		}, func(e agent.Event) {
			if e.Type == agent.EventActivity && e.Text == "Claude 還沒有開始回應" {
				select {
				case got <- e.Text:
				default:
				}
			}
		})
	}()
	select {
	case <-got:
	case <-ctx.Done():
		t.Fatal("沒有收到尚未開始回應的提示")
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("提示後不該自動停止，應等 CLI 自己結束")
	}
}
