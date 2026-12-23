package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

func TestEncodeUserStdin(t *testing.T) {
	t.Parallel()
	line, err := encodeUserStdin("請改做 B", "miniapp-2", "next")
	if err != nil {
		t.Fatal(err)
	}
	if line[len(line)-1] != '\n' {
		t.Fatalf("應以換行結尾: %q", line)
	}
	var got userStdinMsg
	if err := json.Unmarshal(bytes.TrimSpace(line), &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "user" || got.Message.Role != "user" || got.Message.Content != "請改做 B" || got.Priority != "next" || got.UUID != "miniapp-2" {
		t.Fatalf("got %+v", got)
	}
}

func TestStdinSessionReadyToClose(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newStdinSession(nopCloser{&buf})
	if err := s.writeUser("第一則", ""); err != nil {
		t.Fatal(err)
	}
	if s.readyToClose() {
		t.Fatal("還沒 result 不該關")
	}
	s.noteReplay()
	s.noteResult()
	if !s.readyToClose() {
		t.Fatal("第一則已 replay 且有 result，應可關")
	}
	if err := s.writeUser("插話", "next"); err != nil {
		t.Fatal(err)
	}
	if s.readyToClose() {
		t.Fatal("插話尚未 replay，不該關")
	}
	s.noteReplay()
	if !s.readyToClose() {
		t.Fatal("插話已 replay，應可關")
	}
}

func TestIsUserPromptReplay(t *testing.T) {
	t.Parallel()
	prompt, _ := ParseEvent([]byte(`{"type":"user","message":{"content":[{"type":"text","text":"hi"}]}}`))
	if !isUserPromptReplay(prompt) {
		t.Fatal("文字 user 事件應視為提示重播")
	}
	tool, _ := ParseEvent([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"ok"}]}}`))
	if isUserPromptReplay(tool) {
		t.Fatal("tool_result 不是提示重播")
	}
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
