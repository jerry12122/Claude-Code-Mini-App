package antigravity

import (
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// 原生 fixture 對應已驗證的 AGY stream-json：頂層 event step_update (checkpoint, state DONE, 同 conversation_id)，
// 接著 result status SUCCESS。摘要文字、ACTIVE 狀態、錯 conversation_id、失敗結果都不是成功。
func TestAntigravityNativeCompactFixture(t *testing.T) {
	sessionID := "f3a124de-da5a-4e73-97c9-3afe0dacfd89"
	secret := "secret-compact-summary-text"

	successLines := []string{
		`{"event":"init","conversation_id":"` + sessionID + `"}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"user_input","step_index":11}}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"system_message","step_index":12}}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"agent_response","step_index":13,"text_delta":"` + secret + `"}}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"checkpoint","step_index":14}}`,
		`{"event":"result","result":{"status":"SUCCESS","conversation_id":"` + sessionID + `","response":"` + secret + `"}}`,
	}
	events := replayLines(t, successLines, sessionID, true)
	assertCompactNative(t, events, sessionID, secret)

	// 沒有 checkpoint 邊界不得標成原生成功
	noBoundary := []string{
		`{"event":"init","conversation_id":"` + sessionID + `"}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"agent_response","step_index":13,"text_delta":"` + secret + `"}}`,
		`{"event":"result","result":{"status":"SUCCESS","conversation_id":"` + sessionID + `","response":"` + secret + `"}}`,
	}
	if nativeCompact(replayLines(t, noBoundary, sessionID, true)) {
		t.Fatal("沒有頂層 checkpoint 邊界不得當成成功")
	}

	// checkpoint 狀態為 ACTIVE 不得當成成功
	activeBoundary := []string{
		`{"event":"init","conversation_id":"` + sessionID + `"}`,
		`{"event":"step_update","step_update":{"state":"ACTIVE","conversation_id":"` + sessionID + `","step_type":"checkpoint","step_index":14}}`,
		`{"event":"result","result":{"status":"SUCCESS","conversation_id":"` + sessionID + `","response":"` + secret + `"}}`,
	}
	if nativeCompact(replayLines(t, activeBoundary, sessionID, true)) {
		t.Fatal("checkpoint 為 ACTIVE 狀態不得當成成功")
	}

	// 錯 session 不得標成原生成功
	wrong := []string{
		`{"event":"init","conversation_id":"other-session"}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"other-session","step_type":"checkpoint","step_index":14}}`,
		`{"event":"result","result":{"status":"SUCCESS","conversation_id":"other-session"}}`,
	}
	if nativeCompact(replayLines(t, wrong, sessionID, true)) {
		t.Fatal("其他 session 的 checkpoint 不得當成成功")
	}

	// checkpoint 對了但 result ERROR 不得標成原生成功
	failed := []string{
		`{"event":"init","conversation_id":"` + sessionID + `"}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"checkpoint","step_index":14}}`,
		`{"event":"result","result":{"status":"ERROR","conversation_id":"` + sessionID + `","error":"boom"}}`,
	}
	if nativeCompact(replayLines(t, failed, sessionID, true)) {
		t.Fatal("result 為 ERROR 不得當成成功")
	}

	// checkpoint 對了但 result 的 conversation_id 不一致不得標成原生成功
	wrongResultConv := []string{
		`{"event":"init","conversation_id":"` + sessionID + `"}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"checkpoint","step_index":14}}`,
		`{"event":"result","result":{"status":"SUCCESS","conversation_id":"other-session"}}`,
	}
	if nativeCompact(replayLines(t, wrongResultConv, sessionID, true)) {
		t.Fatal("result 的 conversation_id 不一致不得當成成功")
	}

	// 普通訊息 prompt（非 /compact）正常吐文字且不會觸發 EventCompactBoundary
	normalPrompt := []string{
		`{"event":"init","conversation_id":"` + sessionID + `"}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"agent_response","step_index":1,"text_delta":"hello world"}}`,
		`{"event":"step_update","step_update":{"state":"DONE","conversation_id":"` + sessionID + `","step_type":"checkpoint","step_index":2}}`,
		`{"event":"result","result":{"status":"SUCCESS","conversation_id":"` + sessionID + `","response":"hello world"}}`,
	}
	normalEvents := replayLines(t, normalPrompt, sessionID, false)
	for _, e := range normalEvents {
		if e.Type == agent.EventCompactBoundary {
			t.Fatal("普通 prompt 不得觸發 EventCompactBoundary")
		}
	}
	sawHello := false
	for _, e := range normalEvents {
		if e.Type == agent.EventDelta && strings.Contains(e.Text, "hello world") {
			sawHello = true
		}
	}
	if !sawHello {
		t.Fatal("普通 prompt 應正常輸出 text delta")
	}
}

func replayLines(t *testing.T, lines []string, sessionID string, isCompact bool) []agent.Event {
	t.Helper()
	r := &Runner{}
	st := &dispatchState{
		sessionID:     sessionID,
		compact:       isCompact,
		expectSession: sessionID,
	}
	var events []agent.Event
	cb := func(e agent.Event) {
		events = append(events, e)
	}
	for _, line := range lines {
		ev, err := ParseEvent([]byte(line))
		if err != nil {
			t.Fatalf("ParseEvent: %v (line: %s)", err, line)
		}
		r.dispatch(ev, cb, st)
	}
	return events
}

func nativeCompact(events []agent.Event) bool {
	var boundary string
	for _, e := range events {
		if e.Type == agent.EventCompactBoundary && boundary == "" {
			boundary = e.SessionID
		}
		if e.Type == agent.EventDone && e.CompactNative && boundary != "" && e.SessionID == boundary {
			return true
		}
	}
	return false
}

func assertCompactNative(t *testing.T, events []agent.Event, sessionID, secret string) {
	t.Helper()
	if !nativeCompact(events) {
		t.Fatalf("同一 session 的頂層 checkpoint DONE 與 SUCCESS 結果應標成原生成功: %+v", events)
	}
	var sawBoundary bool
	for _, e := range events {
		if e.Type == agent.EventCompactBoundary {
			sawBoundary = true
			if e.SessionID != sessionID {
				t.Fatalf("EventCompactBoundary session_id=%q 應為 %q", e.SessionID, sessionID)
			}
		}
		if strings.Contains(e.Text, secret) || strings.Contains(e.ResultText, secret) {
			t.Fatalf("原生摘要外洩至事件中: %+v", e)
		}
	}
	if !sawBoundary {
		t.Fatal("缺少 EventCompactBoundary 事件")
	}
}

func TestPMCompactRequiresNativeConversationIdentity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
	}{
		{
			name: "both missing",
			lines: []string{
				`{"event":"step_update","step_update":{"step_type":"checkpoint","state":"DONE"}}`,
				`{"event":"result","result":{"status":"SUCCESS"}}`,
			},
		},
		{
			name: "checkpoint missing",
			lines: []string{
				`{"event":"init","conversation_id":"expected"}`,
				`{"event":"step_update","step_update":{"step_type":"checkpoint","state":"DONE"}}`,
				`{"event":"result","result":{"status":"SUCCESS","conversation_id":"expected"}}`,
			},
		},
		{
			name: "result missing",
			lines: []string{
				`{"event":"init","conversation_id":"expected"}`,
				`{"event":"step_update","step_update":{"step_type":"checkpoint","state":"DONE","conversation_id":"expected"}}`,
				`{"event":"result","result":{"status":"SUCCESS"}}`,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Runner{}
			st := &dispatchState{compact: true, expectSession: "expected", sessionID: "expected"}
			for _, line := range tc.lines {
				e, err := ParseEvent([]byte(line))
				if err != nil {
					t.Fatal(err)
				}
				r.dispatch(e, func(x agent.Event) {
					if x.Type == agent.EventDone && x.CompactNative {
						t.Fatal("missing native conversation identity was accepted as verified compact")
					}
				}, st)
			}
		})
	}
}
