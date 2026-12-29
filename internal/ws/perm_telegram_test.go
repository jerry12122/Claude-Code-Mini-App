package ws

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

type botCall struct {
	method, text string
	buttons      []string // callback_data
}

// fakeBot 攔下所有送往 api.telegram.org 的要求，不會真的連出去。
type fakeBot struct {
	next http.RoundTripper

	mu         sync.Mutex
	calls      []botCall
	failButton bool          // 帶按鈕的訊息回 400
	hold       chan struct{} // 非 nil 時，sendMessage 等它關閉才回應
}

func useFakeBot(t *testing.T) *fakeBot {
	b := &fakeBot{next: http.DefaultTransport}
	http.DefaultTransport = b
	t.Cleanup(func() { http.DefaultTransport = b.next })
	return b
}

func (b *fakeBot) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.telegram.org" {
		return b.next.RoundTrip(r)
	}
	body, _ := io.ReadAll(r.Body)
	var p struct {
		Text   string `json:"text"`
		Markup struct {
			Rows [][]struct {
				Data string `json:"callback_data"`
			} `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	c := botCall{method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]}
	if json.Unmarshal(body, &p) == nil {
		c.text = p.Text
		for _, row := range p.Markup.Rows {
			for _, btn := range row {
				c.buttons = append(c.buttons, btn.Data)
			}
		}
	} else {
		c.text = string(body)
	}
	b.mu.Lock()
	b.calls = append(b.calls, c)
	fail, hold := b.failButton && len(c.buttons) > 0, b.hold
	b.mu.Unlock()
	if hold != nil && c.method == "sendMessage" {
		<-hold
	}
	status, reply := 200, `{"ok":true,"result":{"message_id":7}}`
	if fail {
		status, reply = 400, `{"ok":false}`
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
}

func (b *fakeBot) of(method string) []botCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []botCall
	for _, c := range b.calls {
		if c.method == method {
			out = append(out, c)
		}
	}
	return out
}

const permOwner = int64(42)

func newPermConn(t *testing.T, on, allow bool) *wsConn {
	t.Helper()
	database, _ := startTestServer(t)
	s, err := database.CreateSession("專案", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddUser(permOwner, "owner"); err != nil {
		t.Fatal(err)
	}
	return &wsConn{database: database, sessionID: s.ID, sess: s, botToken: "1:T", tgUserID: permOwner,
		ho: handlerOptions{telegramButtons: func() (bool, bool) { return on, allow }}}
}

func bashAsk(command string) []agent.PermissionDenial {
	input, _ := json.Marshal(map[string]string{"command": command})
	return []agent.PermissionDenial{{ToolName: "Bash", ToolInput: input}}
}

// ask 在背景發出一次授權請求，等通知送出後回傳那則訊息與結果。
func ask(t *testing.T, b *fakeBot, h *wsConn, ctx context.Context, tools any) (botCall, chan bool) {
	t.Helper()
	before := len(b.of("sendMessage"))
	got := make(chan bool, 1)
	go func() { got <- h.askUser(ctx, tools) }()
	waitFor(t, "通知送出", func() bool { return len(b.of("sendMessage")) > before })
	return b.of("sendMessage")[before], got
}

func (c botCall) button(t *testing.T, kind string) string {
	t.Helper()
	i := slices.IndexFunc(c.buttons, func(s string) bool { return strings.HasSuffix(s, ":"+kind) })
	if i < 0 {
		t.Fatalf("沒有 %s 按鈕: %+v", kind, c)
	}
	return c.buttons[i]
}

func lastEdit(t *testing.T, b *fakeBot, want string) {
	t.Helper()
	waitFor(t, "訊息改成 "+want, func() bool {
		edits := b.of("editMessageText")
		return len(edits) > 0 && strings.HasSuffix(edits[len(edits)-1].text, want) && len(edits[len(edits)-1].buttons) == 0
	})
}

func TestPermMessageButtons(t *testing.T) {
	bash := json.RawMessage(`{"command":"git push"}`)
	big, _ := json.Marshal(map[string]string{"file_path": "a", "content": strings.Repeat("字", 5000)})
	for name, tc := range map[string]struct {
		d         permDetail
		lockAllow bool
		want      bool
		contains  string
	}{
		"完整內容":            {permDetail{Name: "Bash", Input: bash}, true, true, "git push"},
		"內容太長":            {permDetail{Name: "Write", Input: big}, true, false, "請到 App 查看"},
		"ACP 沒有 rawInput": {permDetail{Name: "Write"}, true, false, "請到 App 查看"},
		"rawInput 是 null": {permDetail{Name: "Write", Input: json.RawMessage(`null`)}, true, false, "請到 App 查看"},
		"沒有任何參數":          {permDetail{Name: "Write", Input: json.RawMessage(`{}`)}, true, false, "請到 App 查看"},
		"App 鎖定":          {permDetail{Name: "Bash", Input: bash}, false, false, "已啟用 App 鎖定"},
		"列出所有參數":          {permDetail{Name: "Bash", Input: json.RawMessage(`{"command":"ls","timeout":5,"x":{"y":[1]}}`)}, true, true, `{"y":[1]}`},
		"重複的鍵都要看得到":       {permDetail{Name: "Bash", Input: json.RawMessage(`{"command":"safe","command":"evil"}`)}, true, true, "evil"},
		"審查的說明":           {permDetail{Name: "Bash", Input: bash, Review: &agent.PermissionReview{Summary: "刪除照片", Reason: "找不回來"}}, true, true, "要做什麼：刪除照片\n為什麼問你：找不回來"},
		"改變文字方向的字元":       {permDetail{Name: "Bash", Input: json.RawMessage(`{"command":"a\u202eb"}`)}, true, true, `a\u{202e}b`},
	} {
		text, allow := permMessage("專案", tc.d, tc.lockAllow)
		if allow != tc.want || !strings.Contains(text, tc.contains) || !strings.Contains(text, tc.d.Name) {
			t.Errorf("%s: allow=%v text=%q", name, allow, text)
		}
	}
}

func TestPermMessageLengthCountsUTF16(t *testing.T) {
	limit := 4096 - permResultReserve
	for _, unit := range []string{"a", "字", "😀"} {
		size := func(n int) (string, bool) {
			raw, _ := json.Marshal(map[string]string{"command": strings.Repeat(unit, n)})
			return permMessage("s", permDetail{Name: "Bash", Input: raw}, true)
		}
		base, _ := size(1)
		each := utf16Len(unit)
		fit := (limit-utf16Len(base))/each + 1
		if text, allow := size(fit); !allow || utf16Len(text) > limit {
			t.Errorf("%q 剛好放得下時要能允許: len=%d", unit, utf16Len(text))
		}
		if text, allow := size(fit + 1); allow || utf16Len(text) > limit {
			t.Errorf("%q 超過一個字就不能允許: len=%d", unit, utf16Len(text))
		}
	}
	// 名稱很長時也不能超過上限。
	if text, _ := permMessage(strings.Repeat("😀", 5000), permDetail{Name: "x"}, true); utf16Len(text) > limit {
		t.Errorf("len=%d", utf16Len(text))
	}
}

func TestTelegramPermissionAnswers(t *testing.T) {
	b := useFakeBot(t)
	h := newPermConn(t, true, true)
	ctx := context.Background()

	msgA, gotA := ask(t, b, h, ctx, bashAsk("git push"))
	allowA := msgA.button(t, "a")
	// 非收件人（即使在白名單內）不能回答。
	if err := h.database.AddUser(99, "other"); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[int64]string{99: "你不能回答這個請求", 100: "你不能回答這個請求"} {
		if got := AnswerTelegramPermission(h.database, user, allowA, true); got != want {
			t.Fatalf("user %d: %q", user, got)
		}
	}
	if _, waiting := permPending(h.sessionID); !waiting {
		t.Fatal("請求應該還在等")
	}
	if got := AnswerTelegramPermission(h.database, permOwner, allowA, true); got != "已允許" || !<-gotA {
		t.Fatalf("收件人允許: %q", got)
	}
	lastEdit(t, b, "✅ 已允許")
	if s, _ := h.database.GetSession(h.sessionID); s.PermissionMode != "default" {
		t.Fatalf("權限模式不該改變: %s", s.PermissionMode)
	}

	// 舊按鈕不能放行新請求。
	msgB, gotB := ask(t, b, h, ctx, bashAsk("rm -rf x"))
	if got := AnswerTelegramPermission(h.database, permOwner, allowA, true); got != "這個請求已處理或已失效" {
		t.Fatalf("舊按鈕: %q", got)
	}
	if _, waiting := permPending(h.sessionID); !waiting {
		t.Fatal("新請求應該還在等")
	}
	// 送出之後才啟用 App 鎖定，允許無效、拒絕仍有效。
	if got := AnswerTelegramPermission(h.database, permOwner, msgB.button(t, "a"), false); got != "請到 App 允許" {
		t.Fatalf("鎖定後允許: %q", got)
	}
	if got := AnswerTelegramPermission(h.database, permOwner, msgB.button(t, "d"), false); got != "已拒絕" || <-gotB {
		t.Fatalf("拒絕: %q", got)
	}
	lastEdit(t, b, "❌ 已拒絕")

	// 沒給過允許的訊息，偽造允許資料也沒用。
	msgC, gotC := ask(t, b, h, ctx, []agent.PermissionDenial{{ToolName: "Write"}})
	if len(msgC.buttons) != 1 {
		t.Fatalf("只該有拒絕: %+v", msgC)
	}
	forged := strings.TrimSuffix(msgC.button(t, "d"), "d") + "a"
	if got := AnswerTelegramPermission(h.database, permOwner, forged, true); got != "請到 App 允許" {
		t.Fatalf("偽造允許: %q", got)
	}
	// App 先回答。
	permResolve(h.sessionID, false)
	if <-gotC {
		t.Fatal("App 已拒絕")
	}
	lastEdit(t, b, "❌ 已拒絕")

	// 中斷。
	cctx, cancel := context.WithCancel(ctx)
	msgD, gotD := ask(t, b, h, cctx, bashAsk("sleep 1"))
	cancel()
	if <-gotD {
		t.Fatal("中斷不能算允許")
	}
	lastEdit(t, b, "⏹ 已取消，未執行")
	if got := AnswerTelegramPermission(h.database, permOwner, msgD.button(t, "a"), true); got != "這個請求已處理或已失效" {
		t.Fatalf("中斷後: %q", got)
	}
	for _, data := range []string{"", "perm:", "perm::a", "perm:x", "perm:x:z", "other"} {
		if got := AnswerTelegramPermission(h.database, permOwner, data, true); got != "這個請求已處理或已失效" {
			t.Errorf("%q: %q", data, got)
		}
	}
}

func TestTelegramPermissionRemovedFromWhitelist(t *testing.T) {
	b := useFakeBot(t)
	h := newPermConn(t, true, true)
	h.tgUserID = 777 // 通知收件人，但不在白名單
	msg, got := ask(t, b, h, context.Background(), bashAsk("git push"))
	if text := AnswerTelegramPermission(h.database, 777, msg.button(t, "a"), true); text != "你不能回答這個請求" {
		t.Fatalf("%q", text)
	}
	if _, waiting := permPending(h.sessionID); !waiting {
		t.Fatal("請求應該還在等")
	}
	permResolve(h.sessionID, false)
	<-got
	lastEdit(t, b, "❌ 已拒絕")
}

func TestTelegramPermissionEndsBeforeDelivery(t *testing.T) {
	b := useFakeBot(t)
	b.hold = make(chan struct{})
	h := newPermConn(t, true, true)
	_, got := ask(t, b, h, context.Background(), bashAsk("git push"))
	permResolve(h.sessionID, true)
	if !<-got {
		t.Fatal("App 已允許")
	}
	if len(b.of("editMessageText")) != 0 {
		t.Fatal("訊息還沒送達，不該先修改")
	}
	close(b.hold)
	lastEdit(t, b, "✅ 已允許")
}

func TestTelegramPermissionFallsBackToPlainNotice(t *testing.T) {
	b := useFakeBot(t)
	for name, tc := range map[string]struct{ on, fail bool }{"關閉": {false, false}, "送不出去": {true, true}} {
		b.mu.Lock()
		b.calls, b.failButton = nil, tc.fail
		b.mu.Unlock()
		h := newPermConn(t, tc.on, true)
		_, got := ask(t, b, h, context.Background(), bashAsk("git push"))
		waitFor(t, name+"：一般通知", func() bool {
			sent := b.of("sendMessage")
			last := sent[len(sent)-1]
			return len(last.buttons) == 0 && !strings.Contains(last.text, "git") && len(sent) == map[bool]int{false: 1, true: 2}[tc.fail]
		})
		permResolve(h.sessionID, false)
		<-got
		if n := len(b.of("editMessageText")); n != 0 {
			t.Errorf("%s: 不該修改訊息", name)
		}
	}
}

// 兩端同時回答：只有一個決定生效，而且 Telegram 的提示與實際結果一致。
func TestTelegramPermissionConcurrentAnswers(t *testing.T) {
	b := useFakeBot(t)
	h := newPermConn(t, true, true)
	for range 30 {
		msg, got := ask(t, b, h, context.Background(), bashAsk("git push"))
		var wg sync.WaitGroup
		var hint string
		wg.Add(2)
		go func() { defer wg.Done(); permResolve(h.sessionID, false) }()
		go func() {
			defer wg.Done()
			hint = AnswerTelegramPermission(h.database, permOwner, msg.button(t, "a"), true)
		}()
		wg.Wait()
		if allowed := <-got; allowed != (hint == "已允許") {
			t.Fatalf("結果 %v 與提示 %q 不一致", allowed, hint)
		}
	}
}

func TestACPPermissionDetail(t *testing.T) {
	b := useFakeBot(t)
	h := newPermConn(t, true, true)
	raw := json.RawMessage(`{"CommandLine":"git push"}`)
	for name, tc := range map[string]struct {
		req     agent.PermissionRequest
		buttons int
	}{
		"有內容":    {agent.PermissionRequest{Title: "跑指令", RawInput: raw, Options: []agent.PermissionOption{{OptionID: "y", Kind: "allow_once"}}}, 2},
		"沒有內容":   {agent.PermissionRequest{Title: "跑指令", Options: []agent.PermissionOption{{OptionID: "y", Kind: "allow_once"}}}, 1},
		"只能永久放行": {agent.PermissionRequest{Title: "跑指令", RawInput: raw, Options: []agent.PermissionOption{{OptionID: "y", Kind: "allow_always"}}}, 1},
	} {
		before := len(b.of("sendMessage"))
		got := make(chan string, 1)
		go func() { got <- h.requestACPPermission(context.Background(), tc.req) }()
		waitFor(t, "通知", func() bool { return len(b.of("sendMessage")) > before })
		if msg := b.of("sendMessage")[before]; len(msg.buttons) != tc.buttons {
			t.Errorf("%s: %+v", name, msg)
		}
		permResolve(h.sessionID, false)
		<-got
	}
}
