package claude

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestReadStreamDenialAndErrorOnce(t *testing.T) {
	t.Parallel()
	in := newStdinSession(nopCloser{&bytes.Buffer{}})
	if _, err := in.writeUser("做一件事", ""); err != nil {
		t.Fatal(err)
	}
	id := lastWrittenUUID(t, in)
	stdout := strings.Join([]string{
		`{"type":"user","uuid":"` + id + `","message":{"role":"user","content":"做一件事"}}`,
		`{"type":"result","subtype":"error","is_error":true,"result":"boom","session_id":"s1","permission_denials":[{"tool_name":"Bash","tool_use_id":"tu1","tool_input":{"command":"ls"}}]}`,
	}, "\n") + "\n"

	var events []agent.Event
	steer := make(chan agent.SteerRequest)
	_, _, err := (&Runner{}).readStream(strings.NewReader(stdout), func(e agent.Event) {
		events = append(events, e)
	}, agent.RunOptions{Prompt: "做一件事", Steer: steer}, in)
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	var perm, errs, done int
	for _, e := range events {
		switch e.Type {
		case agent.EventPermDenied:
			perm++
		case agent.EventError:
			errs++
		case agent.EventDone:
			done++
		}
	}
	if perm != 1 || errs != 1 || done != 1 {
		t.Fatalf("失敗與授權應各送一次: perm=%d err=%d done=%d events=%+v", perm, errs, done, events)
	}
}

func TestReadStreamAfterStdinCloseEmitsLaterDone(t *testing.T) {
	in := newStdinSession(nopCloser{&bytes.Buffer{}})
	if _, err := in.writeUser("做一件事", ""); err != nil {
		t.Fatal(err)
	}
	id := lastWrittenUUID(t, in)
	pr, pw := io.Pipe()
	done := make(chan []agent.Event, 1)
	go func() {
		var events []agent.Event
		steer := make(chan agent.SteerRequest)
		_, _, _ = (&Runner{}).readStream(pr, func(e agent.Event) {
			events = append(events, e)
		}, agent.RunOptions{Prompt: "做一件事", Steer: steer}, in)
		done <- events
	}()
	write := func(line string) {
		t.Helper()
		if _, err := io.WriteString(pw, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"type":"user","uuid":"` + id + `","message":{"role":"user","content":"做一件事"}}`)
	write(`{"type":"result","subtype":"success","is_error":false,"result":"第一輪","session_id":"s1"}`)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !in.closedNow() {
		time.Sleep(10 * time.Millisecond)
	}
	if !in.closedNow() {
		t.Fatal("第一個 result 後應關 stdin")
	}
	write(`{"type":"result","subtype":"success","is_error":false,"result":"背景醒來","session_id":"s1"}`)
	_ = pw.Close()
	select {
	case events := <-done:
		var results []string
		for _, e := range events {
			if e.Type == agent.EventDone {
				results = append(results, e.ResultText)
			}
		}
		if len(results) != 2 || results[0] != "第一輪" || results[1] != "背景醒來" {
			t.Fatalf("stdin 關閉後的 result 應立刻送出: %v events=%+v", results, events)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("readStream 沒結束")
	}
}

func lastWrittenUUID(t *testing.T, in *stdinSession) string {
	t.Helper()
	in.mu.Lock()
	defer in.mu.Unlock()
	for id := range in.pending {
		return id
	}
	t.Fatal("沒有 pending uuid")
	return ""
}
