package claude

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestRunReadsSteerFromStdin(t *testing.T) {
	bin := buildSteerFakeCLI(t)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	logPath := filepath.Join(t.TempDir(), "stdin.log")
	t.Setenv("STEER_FAKE_LOG", logPath)

	steer := make(chan string, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	var deltas []string
	done := make(chan error, 1)
	go func() {
		done <- (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt: "先做 A",
			Steer:  steer,
			ExtraArgs: map[string]string{
				agent.ArgPermissionMode: "bypassPermissions",
			},
		}, func(e agent.Event) {
			if e.Type == agent.EventDelta {
				deltas = append(deltas, e.Text)
			}
		})
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		body, _ := os.ReadFile(logPath)
		if strings.Contains(string(body), "先做 A") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	steer <- "改做 B"
	close(steer)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("等待假 CLI 結束逾時")
	}

	body, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	if !strings.Contains(got, "先做 A") || !strings.Contains(got, "改做 B") {
		t.Fatalf("假 CLI 沒讀到兩則 stdin：%q", got)
	}
	joined := strings.Join(deltas, "")
	if !strings.Contains(joined, "先做 A") || !strings.Contains(joined, "改做 B") {
		t.Fatalf("回覆沒涵蓋插話：%q", joined)
	}
}

func buildSteerFakeCLI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(steerFakeSource), 0o644); err != nil {
		t.Fatal(err)
	}
	name := "claude"
	if runtime.GOOS == "windows" {
		name = "claude.exe"
	}
	bin := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", bin, src)
	cmd.Env = os.Environ()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake claude: %v\n%s", err, out)
	}
	return bin
}

const steerFakeSource = `package main

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
)

func main() {
	logPath := os.Getenv("STEER_FAKE_LOG")
	var logf *os.File
	if logPath != "" {
		logf, _ = os.Create(logPath)
		defer logf.Close()
	}
	write := func(v any) {
		b, _ := json.Marshal(v)
		os.Stdout.Write(append(b, '\n'))
	}
	write(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-steer"})
	sc := bufio.NewScanner(os.Stdin)
	var texts []string
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg struct {
			Type    string ` + "`json:\"type\"`" + `
			Message struct {
				Content string ` + "`json:\"content\"`" + `
			} ` + "`json:\"message\"`" + `
		}
		if json.Unmarshal(line, &msg) != nil || msg.Type != "user" {
			continue
		}
		texts = append(texts, msg.Message.Content)
		if logf != nil {
			logf.WriteString(msg.Message.Content + "\n")
			logf.Sync()
		}
		write(map[string]any{"type": "user", "message": map[string]any{"content": []map[string]string{{"type": "text", "text": msg.Message.Content}}}})
		write(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": "看到：" + msg.Message.Content}}})
		if len(texts) >= 2 {
			write(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": strings.Join(texts, " | "), "session_id": "fake-steer"})
			return
		}
	}
}
`
