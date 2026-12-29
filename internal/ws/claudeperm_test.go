package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/cmdguard"
)

func TestClaudeAsker_allowDenyAndDropAnswered(t *testing.T) {
	t.Parallel()
	decision := make(chan bool, 1)
	a, unreg := registerClaudeAsker("s-allow", context.Background(), func(ctx context.Context, tools any) bool {
		if ds, ok := tools.([]agent.PermissionDenial); !ok || len(ds) != 1 || ds[0].ToolName != "Bash" || ds[0].ToolUseID == "" {
			t.Errorf("tools 應與 Claude denial 同形: %#v", tools)
		}
		return <-decision
	}, nil, nil, nil)
	defer unreg()

	decision <- true
	if ok, _ := AskClaudePermission(context.Background(), "s-allow", "Bash", json.RawMessage(`{"command":"x"}`), "u1"); !ok {
		t.Fatal("使用者允許應回 true")
	}
	decision <- false
	ok, msg := AskClaudePermission(context.Background(), "s-allow", "Bash", json.RawMessage(`{}`), "u2")
	if ok || msg == "" {
		t.Fatalf("使用者拒絕應回 false＋原因: %v %q", ok, msg)
	}

	// result.permission_denials 仍會列出已回答的 u2，須剔除；未回答的 u3 保留。
	got := a.dropAnswered([]agent.PermissionDenial{{ToolUseID: "u2"}, {ToolUseID: "u3"}, {ToolUseID: ""}})
	if len(got) != 2 || got[0].ToolUseID != "u3" || got[1].ToolUseID != "" {
		t.Fatalf("dropAnswered=%+v", got)
	}
	var nilAsker *claudeAsker
	if len(nilAsker.dropAnswered([]agent.PermissionDenial{{ToolUseID: "x"}})) != 1 {
		t.Fatal("nil asker（非 bypass 的 run）不應過濾任何 denial")
	}
}

func TestClaudeAsker_noActiveRunDenies(t *testing.T) {
	t.Parallel()
	if ok, msg := AskClaudePermission(context.Background(), "no-such-session", "Bash", nil, "u"); ok || msg == "" {
		t.Fatalf("沒有進行中的 run 必須拒絕: %v %q", ok, msg)
	}
}

// 同一 session 並行的詢問必須一題一題問（pendingPerms 每個 session 只有一格）。
func TestClaudeAsker_serializesPrompts(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	cur, max := 0, 0
	release := make(chan struct{})
	_, unreg := registerClaudeAsker("s-ser", context.Background(), func(ctx context.Context, tools any) bool {
		mu.Lock()
		cur++
		if cur > max {
			max = cur
		}
		mu.Unlock()
		<-release
		mu.Lock()
		cur--
		mu.Unlock()
		return true
	}, nil, nil, nil)
	defer unreg()

	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			AskClaudePermission(context.Background(), "s-ser", "Bash", nil, "u")
		}()
	}
	time.Sleep(100 * time.Millisecond)
	for i := 0; i < 3; i++ {
		release <- struct{}{}
	}
	wg.Wait()
	if max != 1 {
		t.Fatalf("同時進行的詢問數=%d，應為 1", max)
	}
}

// run 被中斷（runCtx 取消）時，等待中的詢問要解除，不可卡住。
func TestClaudeAsker_runCancelUnblocks(t *testing.T) {
	t.Parallel()
	runCtx, cancel := context.WithCancel(context.Background())
	_, unreg := registerClaudeAsker("s-cancel", runCtx, func(ctx context.Context, tools any) bool {
		<-ctx.Done()
		return false
	}, nil, nil, nil)
	defer unreg()
	done := make(chan bool, 1)
	go func() {
		ok, _ := AskClaudePermission(context.Background(), "s-cancel", "Bash", nil, "u")
		done <- ok
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("中斷不可視為允許")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("run 取消後詢問仍卡住")
	}
}

func TestWritePermMCPConfig(t *testing.T) {
	SetClaudePermMCP("http://127.0.0.1:1/mcp/perm", "tok123")
	defer SetClaudePermMCP("", "")
	path, cleanup, err := writePermMCPConfig("sess-9")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"miniapp_perm"`, `"type":"http"`, "http://127.0.0.1:1/mcp/perm", "Bearer tok123", `"X-Miniapp-Session":"sess-9"`} {
		if !strings.Contains(s, want) {
			t.Errorf("設定檔缺少 %s:\n%s", want, s)
		}
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("cleanup 後暫存檔應被刪除")
	}

	SetClaudePermMCP("", "")
	if _, _, err := writePermMCPConfig("x"); err == nil {
		t.Error("未設定 mcp_token 時不應建立設定檔")
	}
}

func TestClaudeRoomBridgeAllowsQuotaOnlyForPM(t *testing.T) {
	SetClaudePermMCP("http://127.0.0.1:1/mcp/perm", "test-perm")
	t.Cleanup(func() { SetClaudePermMCP("", "") })
	opts := handlerOptions{roomBridge: func(sessionID string) (string, string) {
		if sessionID == "pm" {
			return "http://127.0.0.1:1/mcp/room", "test-room"
		}
		return "", ""
	}}
	for _, sessionID := range []string{"pm", "worker"} {
		args := map[string]string{agent.ArgAllowedTools: "Read"}
		_, clean, err := opts.writeClaudeMCPConfig(sessionID, args)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(clean)
		tools := strings.Split(args[agent.ArgAllowedTools], ",")
		if tools[0] != "Read" || slices.Contains(tools, "mcp__miniapp_room__get_quota") != (sessionID == "pm") {
			t.Fatalf("%s tools = %v", sessionID, tools)
		}
	}
}

// openGate 是「開關開著就全部放行」的三關，用來測詢問流程本身。
func openGate(mode string, on func() bool) *riskGate {
	return &riskGate{mode: mode, skipAll: mode == "bypassPermissions", on: on, context: func() string { return "" },
		review: func(context.Context, cmdguard.Subject) cmdguard.Verdict {
			return cmdguard.Verdict{Allow: true, Summary: "x"}
		}}
}

// askUser 是唯一會登記 pendingPerms、改 session 狀態、廣播授權面板的路徑。
// 自動允許不呼叫它，就等於沒有待決詢問。
func TestClaudeAsker_applicability(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		pm       string
		on       bool
		question bool
	}{
		{"on-bypass-tool", "bypassPermissions", true, false},
		{"off-bypass-tool", "bypassPermissions", false, false},
		{"on-default", "default", true, false},
		{"on-acceptEdits", "acceptEdits", true, false},
		{"on-bypass-question", "bypassPermissions", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var asked atomic.Bool
			var questioned atomic.Bool
			sid := "apply-" + tc.name
			_, unreg := registerClaudeAsker(sid, context.Background(), func(ctx context.Context, tools any) bool {
				asked.Store(true)
				return false
			}, func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
				questioned.Store(true)
				return json.RawMessage(`{"answers":{"q":"yes"}}`), nil
			}, openGate(tc.pm, func() bool { return tc.on }), nil)
			defer unreg()

			if tc.question {
				out, err := AskClaudeQuestion(context.Background(), sid, json.RawMessage(`{"questions":[]}`), "q1")
				if err != nil || !questioned.Load() || asked.Load() {
					t.Fatalf("AskUserQuestion 仍應詢問: out=%s err=%v asked=%v questioned=%v", out, err, asked.Load(), questioned.Load())
				}
				return
			}
			ok, _ := AskClaudePermission(context.Background(), sid, "Bash", json.RawMessage(`{"command":"curl --version"}`), "u1")
			wantAllow := tc.pm == "bypassPermissions" && tc.on
			if ok != wantAllow || asked.Load() == wantAllow {
				t.Fatalf("allow=%v asked=%v，wantAllow=%v", ok, asked.Load(), wantAllow)
			}
		})
	}

	t.Run("deny-still-blocked", func(t *testing.T) {
		t.Parallel()
		// deny 規則在 CLI 內擋下，不進授權通道；開關開也不把這筆改成允許。
		pending, blocked := splitDenials([]agent.PermissionDenial{{
			ToolName: "Bash", ToolUseID: "deny-1",
			ToolInput:     json.RawMessage(`{"command":"rm -rf /"}`),
			BlockedByRule: true,
		}})
		if len(pending) != 0 || len(blocked) != 1 || !blocked[0].BlockedByRule {
			t.Fatalf("deny 應仍被擋: pending=%+v blocked=%+v", pending, blocked)
		}
	})
}

func TestClaudeAsker_readFailureAsks(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	database := openQuotaDB(t)
	_ = database.Close()
	var asked atomic.Bool
	_, unreg := registerClaudeAsker("s-readerr", context.Background(), func(ctx context.Context, tools any) bool {
		asked.Store(true)
		return false
	}, nil, openGate("bypassPermissions", func() bool { return ReviewEnabled(database) }), nil)
	defer unreg()

	ok, _ := AskClaudePermission(context.Background(), "s-readerr", "Bash", json.RawMessage(`{"command":"curl --version"}`), "u-read")
	if ok || !asked.Load() {
		t.Fatalf("讀設定失敗應走詢問: allow=%v asked=%v", ok, asked.Load())
	}
	if !strings.Contains(buf.String(), "claudeAutoAllowAsk") {
		t.Fatalf("讀設定失敗應寫 log: %s", buf.String())
	}
}

func TestClaudeAsker_switchOnMidRunLeavesFirstPanel(t *testing.T) {
	t.Parallel()
	var on atomic.Bool
	started := make(chan struct{})
	release := make(chan bool)
	defer close(release)
	var asks atomic.Int32
	_, unreg := registerClaudeAsker("s-mid", context.Background(), func(ctx context.Context, tools any) bool {
		asks.Add(1)
		select {
		case <-started:
		default:
			close(started)
		}
		return <-release
	}, nil, openGate("bypassPermissions", on.Load), nil)
	defer unreg()

	done1 := make(chan bool, 1)
	go func() {
		ok, _ := AskClaudePermission(context.Background(), "s-mid", "Bash", json.RawMessage(`{"command":"first"}`), "u-first")
		done1 <- ok
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("第一個詢問沒有進入面板")
	}
	on.Store(true)

	ctx2, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ok2, _ := AskClaudePermission(ctx2, "s-mid", "Bash", json.RawMessage(`{"command":"second"}`), "u-second")
	if !ok2 {
		t.Fatal("第二個詢問應自動允許")
	}
	select {
	case <-done1:
		t.Fatal("第一個面板不應被自動答覆")
	case <-time.After(50 * time.Millisecond):
	}
	if asks.Load() != 1 {
		t.Fatalf("askUser 次數=%d，第一個面板應保持等待", asks.Load())
	}
	release <- true
	select {
	case ok := <-done1:
		if !ok {
			t.Fatal("第一個仍應等使用者允許")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("第一個詢問沒有在使用者回答後結束")
	}
}

func TestClaudeAskAudit_recordAndLogTruncation(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	type saved struct{ tool, content string }
	var records []saved
	audit := newClaudeAskAudit("sess-audit")
	audit.bindSave(func(tool, _, content string) { records = append(records, saved{tool, content}) })
	_, unreg := registerClaudeAsker("s-audit", context.Background(), func(ctx context.Context, tools any) bool {
		t.Error("自動允許不應呼叫 askUser")
		return false
	}, nil, openGate("bypassPermissions", func() bool { return true }), audit.record)
	defer unreg()

	ok, _ := AskClaudePermission(context.Background(), "s-audit", "Bash", json.RawMessage(`{"command":"curl --version"}`), "u-curl")
	if !ok || len(records) != 1 || records[0].tool != "Bash" || records[0].content != "curl --version" {
		t.Fatalf("紀錄應含 Bash 與完整命令: allow=%v records=%+v", ok, records)
	}
	if strings.Contains(records[0].content, "已自動允許") {
		t.Fatalf("紀錄內容不應再寫提示句: %q", records[0].content)
	}
	logText := buf.String()
	if !strings.Contains(logText, "sess-audit") || !strings.Contains(logText, "Bash") || !strings.Contains(logText, "curl --version") {
		t.Fatalf("log 應含 session、工具與命令: %s", logText)
	}

	long := strings.Repeat("a", 500)
	body, err := json.Marshal(map[string]string{"command": long})
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := AskClaudePermission(context.Background(), "s-audit", "Bash", body, "u-long"); !ok {
		t.Fatal("長命令仍應允許")
	}
	if len(records) != 2 || records[1].content != long {
		t.Fatalf("畫面應保存完整 500 字命令: %+v", records)
	}
	if strings.Contains(buf.String(), strings.Repeat("a", 201)) || !strings.Contains(buf.String(), strings.Repeat("a", 200)+"…") {
		t.Fatal("log 摘要仍應截成 200 字元加標記")
	}

	wide := strings.Repeat("字", 250)
	body, err = json.Marshal(map[string]string{"command": wide})
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := AskClaudePermission(context.Background(), "s-audit", "Bash", body, "u-wide"); !ok {
		t.Fatal("中文長命令仍應允許")
	}
	if records[2].content != wide {
		t.Fatalf("畫面應保存完整中文命令: %q", records[2].content)
	}
	if !strings.Contains(buf.String(), strings.Repeat("字", 200)+"…") {
		t.Fatal("log 應按字元截斷")
	}

	if ok, _ := AskClaudePermission(context.Background(), "s-audit", "Read", json.RawMessage(`{"file_path": "a.go"}`), "u-read"); !ok {
		t.Fatal("非 Bash 仍應允許")
	}
	if records[3].tool != "Read" || !strings.Contains(records[3].content, `"file_path"`) || !strings.Contains(records[3].content, "a.go") {
		t.Fatalf("非 Bash 應保存排版過的 input JSON: %+v", records[3])
	}
	if !strings.Contains(buf.String(), "file_path") || !strings.Contains(buf.String(), "a.go") {
		t.Fatal("log 摘要仍應是壓縮 JSON")
	}

	huge := strings.Repeat("b", 20050)
	body, err = json.Marshal(map[string]string{"command": huge})
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := AskClaudePermission(context.Background(), "s-audit", "Bash", body, "u-huge"); !ok {
		t.Fatal("超長命令仍應允許")
	}
	if !strings.HasPrefix(records[4].content, strings.Repeat("b", 20000)) || !strings.Contains(records[4].content, "已截斷") {
		t.Fatalf("超過 20000 字應截斷並寫明: len=%d", len([]rune(records[4].content)))
	}
}

func TestClaudeAskAudit_noticeUnavailableStillAllows(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	audit := newClaudeAskAudit("sess-nolog-notice")
	// 尚未 bindSave：只寫 log，仍允許。
	_, unreg := registerClaudeAsker("s-nonotice", context.Background(), func(ctx context.Context, tools any) bool {
		t.Error("不應詢問")
		return false
	}, nil, openGate("bypassPermissions", func() bool { return true }), audit.record)
	defer unreg()

	ok, _ := AskClaudePermission(context.Background(), "s-nonotice", "Bash", json.RawMessage(`{"command":"curl --version"}`), "u-bare")
	if !ok {
		t.Fatal("回覆附加尚未就緒時仍應允許")
	}
	text := buf.String()
	if !strings.Contains(text, "sess-nolog-notice") || !strings.Contains(text, "Bash") || !strings.Contains(text, "curl --version") {
		t.Fatalf("仍應寫 log: %s", text)
	}
}
