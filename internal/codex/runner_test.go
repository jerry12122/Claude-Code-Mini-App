package codex

import (
	"errors"
	"strings"
	"testing"
)

func TestParseEventThreadStarted(t *testing.T) {
	ev, err := ParseEvent([]byte(`{"type":"thread.started","thread_id":"abc-123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if ev.ThreadID != "abc-123" {
		t.Fatalf("thread_id=%q", ev.ThreadID)
	}
}

func TestErrorMessageUnwrapsAPIJSON(t *testing.T) {
	ev := &StreamEvent{Message: `{"type":"error","status":400,"error":{"message":"The model gpt-nope does not exist"}}`}
	if got := ErrorMessage(ev); got != "The model gpt-nope does not exist" {
		t.Fatalf("ErrorMessage=%q", got)
	}
}

func TestClassifyRunnerErrorKeepsLoginHint(t *testing.T) {
	err := classifyRunnerError("not logged in\n", errors.New("exit status 1"))
	if err == nil || !strings.Contains(err.Error(), "codex 認證失敗") || !strings.Contains(err.Error(), "not logged in") {
		t.Fatalf("classify=%v", err)
	}
}

func TestStderrFallbackStripsStdinNotice(t *testing.T) {
	err := classifyRunnerError(stdinNotice+"\nboom\n", errors.New("exit status 2"))
	if err == nil || err.Error() != "codex failed: boom" {
		t.Fatalf("classify=%v", err)
	}
}

func TestActivityLabel(t *testing.T) {
	if ActivityLabel("command_execution") != "執行指令" {
		t.Fatal("command_execution label")
	}
	if ActivityLabel("reasoning") != "" {
		t.Fatal("reasoning should be ignored")
	}
}

func TestItemActivityText(t *testing.T) {
	item := &Item{Type: "file_change", Changes: []struct {
		Path string `json:"path"`
	}{{Path: "a.go"}, {Path: "b.go"}}}
	if got := item.ActivityText(); got != "修改檔案：a.go, b.go" {
		t.Fatalf("activity=%q", got)
	}
	reason := &appServerItemPayload{Type: "reasoning", Summary: []string{"Checking files"}, Content: []string{"thinking detail"}}
	if got := appServerReasoningText(reason); got != "Checking files\nthinking detail" {
		t.Fatalf("reasoning=%q", got)
	}
	if appServerItemActivity(reason) != "" {
		t.Fatal("reasoning should not emit activity")
	}
	files := &appServerItemPayload{Type: "fileChange", Changes: []struct {
		Path string `json:"path"`
	}{{Path: "a.go"}, {Path: "b.go"}}}
	if got := appServerItemActivity(files); got != "修改檔案：a.go, b.go" {
		t.Fatalf("file activity=%q", got)
	}
	tool := &appServerItemPayload{Type: "mcpToolCall", Server: "docs", Tool: "search", Arguments: []byte(`{"query":"Go docs"}`)}
	if got := appServerItemActivity(tool); got != "docs/search：Go docs" {
		t.Fatalf("tool activity=%q", got)
	}
}
