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

	steer := make(chan agent.SteerRequest, 1)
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
	ack := make(chan error, 1)
	steer <- agent.SteerRequest{Text: "改做 B", Ack: ack}
	if err := <-ack; err != nil {
		t.Fatalf("寫入插話: %v", err)
	}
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
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) < 2 {
		t.Fatalf("應記下兩則 uuid: %q", got)
	}
	u1 := strings.Fields(lines[0])[0]
	u2 := strings.Fields(lines[1])[0]
	if u1 == "" || u1 == u2 || u1 == "miniapp-1" {
		t.Fatalf("同一輪兩則 uuid 應不同: %q", got)
	}
}

func TestRunUUIDDiffersAcrossTurns(t *testing.T) {
	bin := buildSteerFakeCLI(t)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	logPath := filepath.Join(t.TempDir(), "stdin.log")
	t.Setenv("STEER_FAKE_LOG", logPath)
	t.Setenv("STEER_FAKE_ONCE", "1")

	runOnce := func(prompt, session string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		err := (&Runner{}).Run(ctx, agent.RunOptions{
			Prompt:    prompt,
			SessionID: session,
			ExtraArgs: map[string]string{agent.ArgPermissionMode: "bypassPermissions"},
		}, func(agent.Event) {})
		if err != nil {
			t.Fatalf("Run %s: %v", prompt, err)
		}
	}
	runOnce("第一輪", "")
	runOnce("第二輪", "fake-steer")
	body, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 2 {
		t.Fatalf("兩輪應各寫一則: %q", body)
	}
	u1 := strings.Fields(lines[0])[0]
	u2 := strings.Fields(lines[1])[0]
	if u1 == "" || u2 == "" || u1 == u2 {
		t.Fatalf("兩輪 uuid 不可重複: %q", body)
	}
}

func TestRunFirstWriteFailureKeepsStderr(t *testing.T) {
	bin := buildFailCLI(t)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	err := (&Runner{}).Run(ctx, agent.RunOptions{
		Prompt:    "hi",
		SessionID: "missing-session",
		ExtraArgs: map[string]string{agent.ArgPermissionMode: "bypassPermissions"},
	}, func(agent.Event) {})
	if err == nil {
		t.Fatal("CLI 立刻失敗應回錯誤")
	}
	if !strings.Contains(err.Error(), "No conversation found") {
		t.Fatalf("應保留 stderr，got %v", err)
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
		logf, _ = os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		defer logf.Close()
	}
	write := func(v any) {
		b, _ := json.Marshal(v)
		os.Stdout.Write(append(b, '\n'))
	}
	write(map[string]any{"type": "system", "subtype": "init", "session_id": "fake-steer"})
	once := os.Getenv("STEER_FAKE_ONCE") == "1"
	sc := bufio.NewScanner(os.Stdin)
	var texts []string
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg struct {
			Type    string ` + "`json:\"type\"`" + `
			UUID    string ` + "`json:\"uuid\"`" + `
			Message struct {
				Content string ` + "`json:\"content\"`" + `
			} ` + "`json:\"message\"`" + `
		}
		if json.Unmarshal(line, &msg) != nil || msg.Type != "user" {
			continue
		}
		texts = append(texts, msg.Message.Content)
		if logf != nil {
			logf.WriteString(msg.UUID + " " + msg.Message.Content + "\n")
			logf.Sync()
		}
		write(map[string]any{"type": "user", "uuid": msg.UUID, "message": map[string]any{"role": "user", "content": msg.Message.Content}})
		write(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": "看到：" + msg.Message.Content}}})
		if once || len(texts) >= 2 {
			write(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": strings.Join(texts, " | "), "session_id": "fake-steer"})
			return
		}
	}
}
`

func buildFailCLI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(failCLISource), 0o644); err != nil {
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
		t.Fatalf("build fail claude: %v\n%s", err, out)
	}
	return bin
}

const failCLISource = `package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "No conversation found with session ID: missing-session")
	os.Exit(1)
}
`
