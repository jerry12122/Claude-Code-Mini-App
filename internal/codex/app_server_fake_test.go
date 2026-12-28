package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	envFakeAppServer       = "FAKE_CODEX_APP_SERVER"
	envFakeGrandchild      = "FAKE_CODEX_GRANDCHILD"
	envFakeGrandchildMode  = "FAKE_CODEX_GRANDCHILD_MODE"
	envFakeScenario        = "FAKE_CODEX_SCENARIO"
	envFakeTrace           = "FAKE_CODEX_TRACE"
	envFakeIgnoreInterrupt = "FAKE_CODEX_IGNORE_INTERRUPT"
	envFakeTrailingCount   = "FAKE_CODEX_TRAILING_COUNT"
	envFakeTrailingSize    = "FAKE_CODEX_TRAILING_SIZE"
)

type fakeTraceEntry struct {
	Kind        string          `json:"kind"`
	PID         int             `json:"pid,omitempty"`
	Args        []string        `json:"args,omitempty"`
	CWD         string          `json:"cwd,omitempty"`
	Home        string          `json:"home,omitempty"`
	CodexHome   string          `json:"codex_home,omitempty"`
	UserProfile string          `json:"user_profile,omitempty"`
	Method      string          `json:"method,omitempty"`
	ID          json.RawMessage `json:"id,omitempty"`
	Message     json.RawMessage `json:"message,omitempty"`
	ExitCode    *int            `json:"exit_code,omitempty"`
	Timestamp   int64           `json:"ts_ms"`
}

func TestMain(m *testing.M) {
	if os.Getenv(envFakeGrandchild) == "1" {
		os.Exit(runFakeGrandchild())
	}
	if os.Getenv(envFakeAppServer) == "1" {
		os.Exit(runFakeCodexAppServer())
	}
	os.Exit(m.Run())
}

func runFakeGrandchild() int {
	tracePath := os.Getenv(envFakeTrace)
	appendFakeTrace(tracePath, fakeTraceEntry{Kind: "grandchild_start", PID: os.Getpid()})
	if os.Getenv(envFakeGrandchildMode) == "noisy_stdout" {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stdout.WriteString(`{"method":"configWarning","params":{"summary":"orphan trickle","details":null}}` + "\n"); err != nil {
				break
			}
			time.Sleep(40 * time.Millisecond)
		}
	} else {
		time.Sleep(8 * time.Second)
	}
	code := 0
	appendFakeTrace(tracePath, fakeTraceEntry{Kind: "grandchild_exit", PID: os.Getpid(), ExitCode: &code})
	return 0
}

// setupFakeCodexBin 將 CODEX_BIN 指回測試執行檔並以 SameFile 驗證不會誤觸真實 codex。
func setupFakeCodexBin(t *testing.T, scenario string) (workDir string, tracePath string) {
	t.Helper()

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	t.Setenv("CODEX_BIN", exe)

	resolved, err := ResolveBin()
	if err != nil {
		t.Fatalf("ResolveBin: %v", err)
	}
	exeInfo, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("stat exe %q: %v", exe, err)
	}
	resolvedInfo, err := os.Stat(resolved)
	if err != nil {
		t.Fatalf("stat resolved %q: %v", resolved, err)
	}
	if !os.SameFile(exeInfo, resolvedInfo) {
		t.Fatalf("ResolveBin=%q is not SameFile as test executable %q", resolved, exe)
	}

	tmpHome := t.TempDir()
	tmpCodexHome := filepath.Join(tmpHome, ".codex")
	if err := os.MkdirAll(tmpCodexHome, 0o755); err != nil {
		t.Fatalf("mkdir fake CODEX_HOME: %v", err)
	}
	t.Setenv("HOME", tmpHome)
	t.Setenv("USERPROFILE", tmpHome)
	t.Setenv("CODEX_HOME", tmpCodexHome)
	t.Setenv("CODEX_API_KEY", "")

	workDir = t.TempDir()
	tracePath = filepath.Join(t.TempDir(), "fake-codex-trace.jsonl")

	t.Setenv(envFakeAppServer, "1")
	t.Setenv(envFakeGrandchild, "")
	t.Setenv(envFakeGrandchildMode, "")
	t.Setenv(envFakeScenario, scenario)
	t.Setenv(envFakeTrace, tracePath)
	t.Setenv(envFakeIgnoreInterrupt, "")
	t.Setenv(envFakeTrailingCount, "")
	t.Setenv(envFakeTrailingSize, "")
	return workDir, tracePath
}

func readFakeTrace(t *testing.T, tracePath string) []fakeTraceEntry {
	t.Helper()
	data, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatalf("read trace %q: %v", tracePath, err)
	}
	var entries []fakeTraceEntry
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e fakeTraceEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("unmarshal trace line %q: %v", line, err)
		}
		entries = append(entries, e)
	}
	return entries
}

func appendFakeTrace(tracePath string, entry fakeTraceEntry) {
	if tracePath == "" {
		return
	}
	entry.Timestamp = time.Now().UnixMilli()
	b, err := json.Marshal(entry)
	if err != nil {
		return
	}
	f, err := os.OpenFile(tracePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

type fakeRPCMsg struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type fakeAppServerHarness struct {
	scenario  string
	tracePath string
	inCh      chan fakeRPCMsg
	eofCh     chan struct{}
	writeMu   sync.Mutex
	threadID  string
	turnID    string
	model     string
	cwd       string
	sandbox   string
}

func (h *fakeAppServerHarness) exitWith(code int) int {
	appendFakeTrace(h.tracePath, fakeTraceEntry{
		Kind:     "exit",
		PID:      os.Getpid(),
		ExitCode: &code,
	})
	return code
}

func (h *fakeAppServerHarness) emitLine(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.emitRaw(string(append(b, '\n')))
}

func (h *fakeAppServerHarness) emitRaw(raw string) {
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_, _ = os.Stdout.WriteString(raw)
}

func (h *fakeAppServerHarness) waitMsg(timeout time.Duration) (fakeRPCMsg, bool) {
	select {
	case msg := <-h.inCh:
		return msg, true
	case <-h.eofCh:
		return fakeRPCMsg{}, false
	case <-time.After(timeout):
		return fakeRPCMsg{}, false
	}
}

func (h *fakeAppServerHarness) waitEOF(timeout time.Duration) {
	select {
	case <-h.eofCh:
	case <-time.After(timeout):
	}
}

func runFakeCodexAppServer() int {
	h := &fakeAppServerHarness{
		scenario:  os.Getenv(envFakeScenario),
		tracePath: os.Getenv(envFakeTrace),
		inCh:      make(chan fakeRPCMsg, 16),
		eofCh:     make(chan struct{}),
		threadID:  "thr_plan_new_1",
		turnID:    "turn_plan_1",
		model:     "gpt-5.4",
	}
	args := os.Args[1:]
	cwd, _ := os.Getwd()
	appendFakeTrace(h.tracePath, fakeTraceEntry{Kind: "start", PID: os.Getpid(), Args: args, CWD: cwd, Home: os.Getenv("HOME"), CodexHome: os.Getenv("CODEX_HOME"), UserProfile: os.Getenv("USERPROFILE")})
	if h.scenario == "plan_early_descendant" {
		// 在讀 stdin 或握手前就建立後代，讓測試能控制舊版 Start→Assign 競態。
		h.spawnStdoutGrandchild()
	}
	if h.scenario == "exec_resume_probe" && len(args) >= 3 && args[0] == "exec" && args[1] == "resume" {
		h.emitLine(map[string]any{"type": "thread.started", "thread_id": args[2]})
		h.emitLine(map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "id": "exec", "text": "ordinary-exec-resumed"}})
		h.emitLine(map[string]any{"type": "turn.completed"})
		return h.exitWith(0)
	}
	if len(args) == 0 || args[0] != "app-server" {
		return h.exitWith(97)
	}
	go h.readStdin()

	if ok, code := h.handshake(); !ok {
		return code
	}
	if strings.HasPrefix(h.scenario, "setter_") {
		return h.runSetterScenario()
	}
	if strings.HasPrefix(h.scenario, "chat_") {
		return h.runChatTurnScenario()
	}
	return h.runPlanTurnScenario()
}

func (h *fakeAppServerHarness) readStdin() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg fakeRPCMsg
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		appendFakeTrace(h.tracePath, fakeTraceEntry{
			Kind:    "stdin",
			Method:  msg.Method,
			ID:      msg.ID,
			Message: json.RawMessage(append([]byte(nil), line...)),
		})
		h.inCh <- msg
	}
	appendFakeTrace(h.tracePath, fakeTraceEntry{Kind: "stdin_eof"})
	close(h.eofCh)
}

func (h *fakeAppServerHarness) handshake() (bool, int) {
	for {
		msg, ok := h.waitMsg(5 * time.Second)
		if !ok {
			return false, h.exitWith(10)
		}
		if msg.Method == "initialize" {
			h.emitLine(map[string]any{
				"id": msg.ID,
				"result": map[string]any{
					"userAgent":      "fake-codex/0.169.1",
					"platformFamily": "windows",
					"platformOs":     "windows",
				},
			})
			break
		}
	}
	msg, ok := h.waitMsg(5 * time.Second)
	if !ok || msg.Method != "initialized" {
		return false, h.exitWith(11)
	}
	h.emitLine(map[string]any{
		"method": "configWarning",
		"params": map[string]any{"summary": "synthetic notice", "details": nil},
	})

	msg, ok = h.waitMsg(5 * time.Second)
	if !ok {
		return false, h.exitWith(12)
	}
	for msg.Method == "config/read" {
		if h.scenario == "chat_side_config_error" {
			h.emitLine(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32603, "message": "config unavailable"}})
		} else {
			h.emitLine(map[string]any{
				"id": msg.ID,
				"result": map[string]any{
					"config": map[string]any{
						"model":                  "gpt-default",
						"model_reasoning_effort": "medium",
						"mcp_servers":            map[string]any{"fake-mcp": map[string]any{"url": "http://127.0.0.1:1"}},
					},
				},
			})
		}
		msg, ok = h.waitMsg(5 * time.Second)
		if !ok {
			return false, h.exitWith(12)
		}
	}
	var tp struct {
		ThreadID     string `json:"threadId"`
		Model        string `json:"model"`
		CWD          string `json:"cwd"`
		Sandbox      string `json:"sandbox"`
		ExcludeTurns bool   `json:"excludeTurns"`
	}
	_ = json.Unmarshal(msg.Params, &tp)
	if tp.Model != "" {
		h.model = tp.Model
	}
	h.cwd = tp.CWD
	h.sandbox = tp.Sandbox

	switch msg.Method {
	case "thread/start":
		if strings.HasPrefix(h.scenario, "setter_") || h.scenario == "plan_resume_happy" || h.scenario == "plan_resume_exclude_turns_check" {
			return false, h.exitWith(13)
		}
		h.emitThreadResult(msg.ID, h.threadID, h.cwd, "")
		return true, 0
	case "thread/fork":
		forkID := h.threadID
		if h.scenario == "chat_side_same_thread" {
			forkID = tp.ThreadID
		}
		if h.scenario == "chat_side_writable" {
			h.sandbox = "danger-full-access"
		}
		h.emitThreadResult(msg.ID, forkID, h.cwd, "")
		return true, 0
	case "thread/resume":
		if tp.ThreadID != "" {
			h.threadID = tp.ThreadID
		}
		respID, respCWD := h.threadID, h.cwd
		if h.scenario == "plan_resume_wrong_thread" {
			respID = "thr_mismatched_other"
		}
		if h.scenario == "plan_resume_wrong_cwd" {
			respCWD = filepath.Join(filepath.Dir(h.cwd), "other-cwd")
		}
		hugeTurns := ""
		if (h.scenario == "plan_resume_exclude_turns_check" || h.scenario == "setter_resume_exclude_turns_check") && !tp.ExcludeTurns {
			// 合成 >4MB 未分頁 turns，驗證未送 excludeTurns:true 時會觸發 scanner 上限風險（非真實 provider 閾值）。
			hugeTurns = strings.Repeat("x", 5<<20)
		}
		h.emitThreadResult(msg.ID, respID, respCWD, hugeTurns)
		if h.scenario == "plan_resume_wrong_thread" || h.scenario == "plan_resume_wrong_cwd" {
			h.waitEOF(2 * time.Second)
			return false, h.exitWith(0)
		}
		if h.scenario == "setter_premature_eof" {
			return false, h.exitWith(0)
		}
		return true, 0
	default:
		return false, h.exitWith(14)
	}
}

func (h *fakeAppServerHarness) emitThreadResult(id json.RawMessage, threadID, cwd, hugeTurns string) {
	threadObj := map[string]any{"id": threadID, "cwd": cwd, "model": h.model}
	if hugeTurns != "" {
		threadObj["turns"] = hugeTurns
	}
	h.emitLine(map[string]any{
		"id": id,
		"result": map[string]any{
			"thread":         threadObj,
			"model":          h.model,
			"cwd":            cwd,
			"approvalPolicy": "never",
			"sandbox":        fakeSandboxResult(h.sandbox),
		},
	})
}

func (h *fakeAppServerHarness) runSetterScenario() int {
	var msg fakeRPCMsg
	for {
		var ok bool
		msg, ok = h.waitMsg(5 * time.Second)
		if !ok {
			return h.exitWith(20)
		}
		if msg.Method == "turn/start" {
			return h.exitWith(99)
		}
		if msg.Method == "thread/settings/update" {
			break
		}
	}
	switch h.scenario {
	case "setter_rpc_error":
		h.emitLine(map[string]any{
			"id":    msg.ID,
			"error": map[string]any{"code": -32602, "message": "invalid collaboration mode"},
		})
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "setter_hang_until_cancel":
		h.waitEOF(10 * time.Second)
		return h.exitWith(0)
	case "setter_wrong_thread_notify":
		h.emitSettingsUpdated(msg.ID, "thr_wrong_other", "default")
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "setter_wrong_mode_notify":
		h.emitSettingsUpdated(msg.ID, h.threadID, "plan")
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "setter_exit_immediately":
		h.emitSettingsUpdated(msg.ID, h.threadID, "default")
		return h.exitWith(0)
	case "setter_trailing":
		h.emitSettingsUpdated(msg.ID, h.threadID, "default")
		h.emitTrailingPadding()
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "setter_grandchild_stdout":
		h.spawnStdoutGrandchild()
		h.emitSettingsUpdated(msg.ID, h.threadID, "default")
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "setter_grandchild_stdio":
		h.spawnGrandchild(true, false)
		h.emitSettingsUpdated(msg.ID, h.threadID, "default")
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	default:
		h.emitSettingsUpdated(msg.ID, h.threadID, "default")
		h.waitEOF(2 * time.Second)
		if h.scenario == "setter_nonzero_exit" {
			return h.exitWith(2)
		}
		return h.exitWith(0)
	}
}

func (h *fakeAppServerHarness) emitSettingsUpdated(id json.RawMessage, threadID, mode string) {
	h.emitLine(map[string]any{"id": id, "result": map[string]any{}})
	h.emitLine(map[string]any{
		"method": "thread/settings/updated",
		"params": map[string]any{
			"threadId": threadID,
			"threadSettings": map[string]any{
				"collaborationMode": map[string]any{"mode": mode},
			},
		},
	})
}

func (h *fakeAppServerHarness) runPlanTurnScenario() int {
	msg, ok := h.waitMsg(5 * time.Second)
	if !ok || msg.Method != "turn/start" {
		return h.exitWith(30)
	}
	h.emitLine(map[string]any{
		"id":     msg.ID,
		"result": map[string]any{"turn": map[string]any{"id": h.turnID, "status": "inProgress"}},
	})
	h.emitLine(map[string]any{
		"method": "turn/started",
		"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "inProgress"}},
	})

	switch h.scenario {
	case "plan_request_user_input_int_id", "plan_request_user_input_str_id":
		var reqID any = 0
		if h.scenario == "plan_request_user_input_str_id" {
			reqID = "req-abc-9"
		}
		h.emitLine(map[string]any{
			"method": "item/tool/requestUserInput",
			"id":     reqID,
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "call_q1"},
		})
		_, _ = h.waitMsg(2 * time.Second)
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_questions_job_cleanup", "plan_questions", "plan_questions_run_now", "plan_questions_int_id", "plan_questions_secret_followup", "plan_questions_bad_id", "plan_questions_nonblocking", "plan_questions_eof", "plan_questions_resolved", "plan_questions_oversize", "plan_questions_wrong_thread", "plan_questions_duplicate_id":
		if h.scenario == "plan_questions_job_cleanup" && bytes.Contains(msg.Params, []byte("wait for RunNow")) {
			h.spawnStdoutGrandchild()
		}
		var id any = "question-rpc"
		if h.scenario == "plan_questions_int_id" {
			id = 0
		}
		if h.scenario == "plan_questions_bad_id" {
			id = []int{3}
		}
		threadID := h.threadID
		if h.scenario == "plan_questions_wrong_thread" {
			threadID = "foreign-thread"
		}
		otherID := "secret"
		if h.scenario == "plan_questions_duplicate_id" {
			otherID = "choice"
		}
		question := "相同題目"
		if h.scenario == "plan_questions_oversize" {
			question = strings.Repeat("界", 6000)
		}
		h.emitLine(map[string]any{"id": id, "method": "item/tool/requestUserInput", "params": map[string]any{
			"threadId": threadID, "turnId": h.turnID, "itemId": "question-item", "isBlocking": h.scenario != "plan_questions_nonblocking",
			"questions": []any{
				map[string]any{"id": "choice", "header": "選項", "question": question, "isOther": false, "isSecret": false, "options": []any{map[string]any{"label": "Yes", "description": "允許"}}},
				map[string]any{"id": otherID, "header": "密文", "question": "相同題目", "isOther": false, "isSecret": true, "options": nil},
			},
		}})
		if (h.scenario == "plan_questions_run_now" || h.scenario == "plan_questions_job_cleanup") && bytes.Contains(msg.Params, []byte("wait for RunNow")) {
			interrupt, ok := h.waitMsg(4 * time.Second)
			if !ok || interrupt.Method != "turn/interrupt" {
				return h.exitWith(95)
			}
			h.emitLine(map[string]any{"id": interrupt.ID, "result": map[string]any{}})
			h.waitEOF(2 * time.Second)
			time.Sleep(35 * time.Millisecond)
			return h.exitWith(0)
		}
		if h.scenario == "plan_questions_eof" {
			return h.exitWith(0)
		}
		if h.scenario == "plan_questions_resolved" {
			h.emitLine(map[string]any{"method": "serverRequest/resolved", "params": map[string]any{"requestId": id, "threadId": threadID}})
		} else {
			answer, ok := h.waitMsg(3 * time.Second)
			if !ok || len(answer.Result) == 0 {
				h.waitEOF(2 * time.Second)
				return h.exitWith(0)
			}
			if h.scenario == "plan_questions_secret_followup" {
				h.emitLine(map[string]any{"id": "followup", "method": "item/tool/requestUserInput", "params": map[string]any{
					"threadId": h.threadID, "turnId": h.turnID, "itemId": "question-with-echo", "isBlocking": true,
					"questions": []any{map[string]any{"id": "confirm", "question": "WS_PRIVATE_ANSWER", "header": "follow up", "options": nil}},
				}})
				_, _ = h.waitMsg(2 * time.Second)
				h.waitEOF(2 * time.Second)
				return h.exitWith(0)
			}
			// 模擬 provider 將秘密拆成兩個串流片段回顯。
			for _, chunk := range []string{"echo: WS_PRIVATE_", "ANSWER done"} {
				h.emitLine(map[string]any{"method": "item/agentMessage/delta", "params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "answer", "delta": chunk}})
			}
		}
		h.emitLine(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}}})
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_unsolicited_permission":
		h.emitLine(map[string]any{
			"method": "item/commandExecution/requestApproval",
			"id":     7,
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "call_perm1"},
		})
		_, _ = h.waitMsg(2 * time.Second)
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_partial_line":
		line := fmt.Sprintf(`{"method":"item/agentMessage/delta","params":{"threadId":%q,"turnId":%q,"itemId":"item_p1","delta":"Hello partial"}}`+"\n", h.threadID, h.turnID)
		h.emitRaw(line[:35])
		time.Sleep(25 * time.Millisecond)
		h.emitRaw(line[35:])
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_malformed_json":
		h.emitRaw("{not-valid-json\n")
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_premature_eof":
		return h.exitWith(0)
	case "plan_wrong_turn_terminal":
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": "wrong_turn_id", "status": "completed"}},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": "wrong_thread_id", "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		return h.exitWith(0)
	case "plan_turn_failed":
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{
				"threadId": h.threadID,
				"turn":     map[string]any{"id": h.turnID, "status": "failed", "error": map[string]any{"message": "synthetic turn failure"}},
			},
		})
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_hang_until_cancel", "plan_interrupt_strict":
		for {
			m, ok := h.waitMsg(10 * time.Second)
			if !ok {
				return h.exitWith(0)
			}
			if m.Method == "turn/interrupt" && os.Getenv(envFakeIgnoreInterrupt) != "1" {
				if isStrictNumericID(m.ID) && h.matchesTurnInterruptParams(m.Params) {
					h.emitLine(map[string]any{"id": json.RawMessage(bytes.TrimSpace(m.ID)), "result": map[string]any{}})
					h.waitEOF(500 * time.Millisecond)
					return h.exitWith(0)
				}
				appendFakeTrace(h.tracePath, fakeTraceEntry{Kind: "interrupt_invalid_id", ID: m.ID})
				if h.scenario == "plan_hang_until_cancel" {
					h.waitEOF(500 * time.Millisecond)
					return h.exitWith(0)
				}
			}
		}
	case "plan_flood_until_killed":
		go func() {
			for i := 0; ; i++ {
				select {
				case <-h.eofCh:
					return
				default:
				}
				h.emitLine(map[string]any{
					"method": "item/agentMessage/delta",
					"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_flood", "delta": fmt.Sprintf("d%d ", i)},
				})
			}
		}()
		h.waitEOF(10 * time.Second)
		return h.exitWith(0)
	case "plan_flood_after_request":
		h.emitLine(map[string]any{
			"method": "item/tool/requestUserInput",
			"id":     5,
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "call_q_flood"},
		})
		for i := 0; i < 500; i++ {
			h.emitLine(map[string]any{
				"method": "item/agentMessage/delta",
				"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_flood", "delta": fmt.Sprintf("d%d ", i)},
			})
		}
		h.waitEOF(10 * time.Second)
		return h.exitWith(0)
	case "plan_oversized_frame":
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_big", "delta": strings.Repeat("Z", 5<<20)},
		})
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_exit_immediately":
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_imm", "delta": "tail"},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		return h.exitWith(0)
	case "plan_trailing":
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_trail", "delta": "tail"},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		h.emitTrailingPadding()
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "plan_grandchild_after_terminal":
		h.spawnStdoutGrandchild()
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_gc", "delta": "tail"},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "plan_grandchild_stdio_after_terminal":
		h.spawnGrandchild(true, false)
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_gc_stdio", "delta": "tail"},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "plan_grandchild_crash_mid":
		h.spawnStdoutGrandchild()
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_gc_crash", "delta": "partial"},
		})
		return h.exitWith(3)
	case "plan_grandchild_stdio_crash_mid":
		h.spawnGrandchild(true, false)
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_gc_stdio_crash", "delta": "partial"},
		})
		return h.exitWith(3)
	case "plan_grandchild_noisy_crash_mid":
		h.spawnGrandchild(true, true)
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_gc_noisy_crash", "delta": "partial"},
		})
		return h.exitWith(3)
	case "plan_grandchild_hang_alive":
		h.spawnStdoutGrandchild()
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_gc_hang", "delta": "alive"},
		})
		h.waitEOF(5 * time.Second)
		return h.exitWith(0)
	case "plan_steer":
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_plan_steer", "delta": "plan-working"},
		})
		steer, ok := h.waitMsg(4 * time.Second)
		if !ok || steer.Method != "turn/steer" {
			return h.exitWith(31)
		}
		h.emitLine(map[string]any{"id": steer.ID, "result": map[string]any{"turnId": h.turnID}})
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_plan_steer2", "delta": "plan-steer-seen"},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		h.waitEOF(2 * time.Second)
		return h.exitWith(0)
	case "plan_500_deltas_immediate_exit":
		h.emitNumberedDeltas(500)
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		return h.exitWith(0)
	case "plan_grandchild_500_deltas_then_terminal":
		h.spawnStdoutGrandchild()
		h.emitNumberedDeltas(500)
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		return h.exitWith(0)
	case "plan_grandchild_stdio_500_deltas_then_terminal":
		h.spawnGrandchild(true, false)
		h.emitNumberedDeltas(500)
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		return h.exitWith(0)
	case "plan_3_deltas_exit5_immediate":
		h.emitNumberedDeltas(3)
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
		})
		return h.exitWith(5)
	default:
		return h.emitHappyPlanStream()
	}
}

func (h *fakeAppServerHarness) emitNumberedDeltas(n int) {
	for i := 0; i < n; i++ {
		h.emitLine(map[string]any{
			"method": "item/agentMessage/delta",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_burst", "delta": fmt.Sprintf("%d,", i)},
		})
	}
}

func (h *fakeAppServerHarness) emitTrailingPadding() {
	count, _ := strconv.Atoi(os.Getenv(envFakeTrailingCount))
	size, _ := strconv.Atoi(os.Getenv(envFakeTrailingSize))
	if count <= 0 {
		count = 20
	}
	if size <= 0 {
		size = 1024
	}
	pad := strings.Repeat("p", size)
	for i := 0; i < count; i++ {
		h.emitLine(map[string]any{
			"method": "thread/tokenUsage/updated",
			"params": map[string]any{"threadId": h.threadID, "pad": pad},
		})
	}
}

func (h *fakeAppServerHarness) spawnStdoutGrandchild() {
	h.spawnGrandchild(false, false)
}

func (h *fakeAppServerHarness) spawnGrandchild(inheritStderr, noisy bool) {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(42)
	}
	c := exec.Command(exe)
	mode := ""
	if noisy {
		mode = "noisy_stdout"
	}
	c.Env = append(os.Environ(), envFakeAppServer+"=0", envFakeGrandchild+"=1", envFakeGrandchildMode+"="+mode)
	c.Stdout = os.Stdout
	if inheritStderr {
		c.Stderr = os.Stderr
	}
	if err := c.Start(); err != nil {
		os.Exit(43)
	}
	appendFakeTrace(h.tracePath, fakeTraceEntry{Kind: "grandchild_spawned", PID: c.Process.Pid})
	_ = c.Process.Release()
}

func isStrictNumericID(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '"' || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	var n int64
	return json.Unmarshal(trimmed, &n) == nil && n > 0
}

func (h *fakeAppServerHarness) matchesTurnInterruptParams(raw json.RawMessage) bool {
	var p struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return false
	}
	return p.ThreadID == h.threadID && p.TurnID == h.turnID
}

func (h *fakeAppServerHarness) emitHappyPlanStream() int {
	h.emitLine(map[string]any{
		"method": "item/started",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{"id": "item_r1", "type": "reasoning", "text": "檢查現況"}},
	})
	h.emitLine(map[string]any{
		"method": "item/started",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{"id": "item_c1", "type": "commandExecution", "command": "git status"}},
	})
	h.emitLine(map[string]any{
		"method": "item/completed",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{"id": "item_c1", "type": "commandExecution", "command": "git status", "status": "completed"}},
	})
	h.emitLine(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_a1", "delta": "First "},
	})
	h.emitLine(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_a1", "delta": "segment"},
	})
	h.emitLine(map[string]any{
		"method": "item/completed",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{"id": "item_a1", "type": "agentMessage", "text": "First segment"}},
	})
	h.emitLine(map[string]any{
		"method": "item/completed",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{"id": "item_a2", "type": "agentMessage", "text": "Second block"}},
	})
	h.emitLine(map[string]any{
		"method": "account/rateLimits/updated",
		"params": map[string]any{"rateLimits": map[string]any{"limitId": "codex"}},
	})
	h.emitLine(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
	})
	h.waitEOF(2 * time.Second)
	if h.scenario == "plan_nonzero_after_completed" {
		return h.exitWith(3)
	}
	return h.exitWith(0)
}

func fakeSandboxResult(sandbox string) map[string]any {
	switch sandbox {
	case "danger-full-access", "dangerFullAccess":
		return map[string]any{"type": "dangerFullAccess"}
	case "workspace-write", "workspaceWrite":
		return map[string]any{"type": "workspaceWrite"}
	default:
		return map[string]any{"type": "readOnly", "networkAccess": false}
	}
}

func (h *fakeAppServerHarness) runChatTurnScenario() int {
	msg, ok := h.waitMsg(5 * time.Second)
	if !ok || msg.Method != "turn/start" {
		return h.exitWith(30)
	}
	h.emitLine(map[string]any{
		"id":     msg.ID,
		"result": map[string]any{"turn": map[string]any{"id": h.turnID, "status": "inProgress"}},
	})
	h.emitLine(map[string]any{
		"method": "turn/started",
		"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "inProgress"}},
	})
	text := "chat-ok"
	if h.scenario == "chat_resume_probe" || h.scenario == "chat_resume_defaults" {
		text = "ordinary-chat-resumed"
	}
	if h.scenario == "chat_reasoning" {
		h.emitLine(map[string]any{
			"method": "item/completed",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{
				"id": "item_reason", "type": "reasoning",
				"summary": []string{"Checking files"},
				"content": []string{"thinking detail"},
			}},
		})
		h.emitLine(map[string]any{
			"method": "item/started",
			"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "item": map[string]any{
				"id": "item_files", "type": "fileChange",
				"changes": []map[string]any{{"path": "a.go"}, {"path": "b.go"}},
			}},
		})
	}
	if h.scenario == "chat_unknown_request" {
		h.emitLine(map[string]any{
			"id":     "elicit-1",
			"method": "mcpServer/elicitation/request",
			"params": map[string]any{"message": "need input"},
		})
		reply, ok := h.waitMsg(4 * time.Second)
		if !ok || string(reply.ID) != `"elicit-1"` || len(reply.Error) == 0 {
			return h.exitWith(32)
		}
	}
	if h.scenario == "chat_turn_failed" {
		h.emitLine(map[string]any{
			"method": "error",
			"params": map[string]any{
				"threadId": h.threadID, "turnId": h.turnID, "willRetry": false,
				"error": map[string]any{"message": "You've hit your usage limit. try again at 7:34 AM."},
			},
		})
		h.emitLine(map[string]any{
			"method": "turn/completed",
			"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{
				"id": h.turnID, "status": "failed",
				"error": map[string]any{"message": "You've hit your usage limit. try again at 7:34 AM."},
			}},
		})
		h.waitEOF(2 * time.Second)
		return h.exitWith(1)
	}
	h.emitLine(map[string]any{
		"method": "item/agentMessage/delta",
		"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_chat", "delta": text},
	})
	if h.scenario == "chat_steer" || h.scenario == "chat_steer_reject" {
		steer, ok := h.waitMsg(4 * time.Second)
		if !ok || steer.Method != "turn/steer" {
			return h.exitWith(31)
		}
		if h.scenario == "chat_steer_reject" {
			h.emitLine(map[string]any{
				"id":    steer.ID,
				"error": map[string]any{"code": -32600, "message": "no active turn to steer"},
			})
		} else {
			h.emitLine(map[string]any{"id": steer.ID, "result": map[string]any{"turnId": h.turnID}})
			h.emitLine(map[string]any{
				"method": "item/agentMessage/delta",
				"params": map[string]any{"threadId": h.threadID, "turnId": h.turnID, "itemId": "item_chat_steer", "delta": " steer-seen"},
			})
		}
	}
	h.emitLine(map[string]any{
		"method": "turn/completed",
		"params": map[string]any{"threadId": h.threadID, "turn": map[string]any{"id": h.turnID, "status": "completed"}},
	})
	if h.scenario == "chat_slow_exit" {
		time.Sleep(2500 * time.Millisecond)
	}
	h.waitEOF(2 * time.Second)
	return h.exitWith(0)
}
