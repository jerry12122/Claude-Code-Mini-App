package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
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

func TestStdinSessionUUIDUniqueAcrossTurns(t *testing.T) {
	t.Parallel()
	var buf1, buf2 bytes.Buffer
	s1 := newStdinSession(nopCloser{&buf1})
	s2 := newStdinSession(nopCloser{&buf2})
	id1, err := s1.writeUser("第一輪", "")
	if err != nil {
		t.Fatal(err)
	}
	id1b, err := s1.writeUser("插話", "next")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := s2.writeUser("第二輪", "")
	if err != nil {
		t.Fatal(err)
	}
	if id1 == "" || id1 == id1b || id1 == id2 || id1b == id2 {
		t.Fatalf("uuid 必須每則都不同: %q %q %q", id1, id1b, id2)
	}
	if id1 == "miniapp-1" || id2 == "miniapp-1" {
		t.Fatal("不可再用固定編號，resume 會被 CLI 去重")
	}
}

func TestStdinSessionReadyToClose(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	s := newStdinSession(nopCloser{&buf})
	id1, err := s.writeUser("第一則", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.readyToClose() {
		t.Fatal("還沒 result 不該關")
	}
	s.noteReplay(id1)
	s.noteResult()
	if !s.readyToClose() {
		t.Fatal("第一則已 replay 且有 result，應可關")
	}
	id2, err := s.writeUser("插話", "next")
	if err != nil {
		t.Fatal(err)
	}
	if s.readyToClose() {
		t.Fatal("插話尚未 replay，不該關")
	}
	s.noteReplay("other-agent-uuid")
	if s.readyToClose() {
		t.Fatal("別人的 uuid 不該算成自己的 replay")
	}
	s.noteReplay(id2)
	if !s.readyToClose() {
		t.Fatal("插話已 replay，應可關")
	}
}

func TestWriteUserDoesNotHoldReadLock(t *testing.T) {
	pr, pw := io.Pipe()
	s := newStdinSession(pw)
	done := make(chan error, 1)
	go func() {
		_, err := s.writeUser(strings.Repeat("x", 256*1024), "")
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	unlocked := make(chan struct{})
	go func() {
		s.noteResult()
		close(unlocked)
	}()
	select {
	case <-unlocked:
	case <-time.After(time.Second):
		t.Fatal("寫入卡住時讀取端拿不到鎖")
	}
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("讀端開始讀之後寫入仍未完成")
	}
	_ = pw.Close()
}

func TestIsUserPromptReplay(t *testing.T) {
	t.Parallel()
	prompt, err := ParseEvent([]byte(`{"type":"user","uuid":"u1","message":{"content":"hi"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !isUserPromptReplay(prompt) || prompt.UUID != "u1" || prompt.TextContent() != "hi" {
		t.Fatalf("字串 content 的 user 重播應能解析: %+v", prompt)
	}
	arr, _ := ParseEvent([]byte(`{"type":"user","message":{"content":[{"type":"text","text":"hi"}]}}`))
	if !isUserPromptReplay(arr) {
		t.Fatal("文字 user 事件應視為提示重播")
	}
	tool, _ := ParseEvent([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"c1","content":"ok"}]}}`))
	if isUserPromptReplay(tool) {
		t.Fatal("tool_result 不是提示重播")
	}
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
