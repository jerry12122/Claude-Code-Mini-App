package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// pollBot 攔下送往 api.telegram.org 的要求；getUpdates 沒有新點擊時等到被取消，和真的 long polling 一樣。
type pollBot struct {
	next http.RoundTripper

	mu       sync.Mutex
	methods  []string
	hints    []string
	conflict bool
	updates  string // 下一次 getUpdates 回傳的內容，用完清空
	waiting  int    // 正在等待的 getUpdates 數
	pushed   chan struct{}
}

func usePollBot(t *testing.T) *pollBot {
	b := &pollBot{next: http.DefaultTransport, pushed: make(chan struct{}, 1)}
	http.DefaultTransport = b
	t.Cleanup(func() { http.DefaultTransport = b.next })
	return b
}

func (b *pollBot) CloseIdleConnections() {
	if c, ok := b.next.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (b *pollBot) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.telegram.org" {
		return b.next.RoundTrip(r)
	}
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	var p struct {
		Timeout int    `json:"timeout"`
		Text    string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	reply := func(status int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	b.mu.Lock()
	b.methods = append(b.methods, method)
	if method != "getUpdates" {
		b.hints = append(b.hints, p.Text)
		b.mu.Unlock()
		return reply(200, `{"ok":true,"result":true}`)
	}
	if b.conflict {
		b.mu.Unlock()
		return reply(409, `{"ok":false}`)
	}
	if p.Timeout == 0 {
		b.mu.Unlock()
		return reply(200, `{"ok":true,"result":[]}`)
	}
	b.waiting++
	b.mu.Unlock()
	defer func() { b.mu.Lock(); b.waiting--; b.mu.Unlock() }()
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-b.pushed:
		b.mu.Lock()
		body := b.updates
		b.updates = ""
		b.mu.Unlock()
		return reply(200, `{"ok":true,"result":[`+body+`]}`)
	}
}

func (b *pollBot) snapshot() (polls, waiting int, hints []string, methods string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, m := range b.methods {
		if m == "getUpdates" {
			polls++
		}
	}
	return polls, b.waiting, append([]string(nil), b.hints...), strings.Join(b.methods, ",")
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("等不到：%s", what)
}

const tgButtonsConfig = "bot_token: \"1:SECRET\"\nwhitelist_tg_ids: [123]\nweb:\n  password: security-test-password\n"

func putTelegramButtons(t *testing.T, base, token string, on bool) {
	t.Helper()
	status, data := lockRequest(t, "PUT", base+"/settings/general", token, map[string]any{"quotaGuardPercent": 90, "telegramPermissionButtons": on})
	if status != 200 || data["telegramPermissionButtons"] != on {
		t.Fatalf("status=%d data=%v", status, data)
	}
}

func TestTelegramReceiverFollowsSetting(t *testing.T) {
	bot := usePollBot(t)
	base := startTestServer(t, tgButtonsConfig)
	token := loginForSecurityTest(t, base)
	state := func() map[string]any {
		status, data := lockRequest(t, "GET", base+"/settings/telegram-buttons", token, nil)
		if status != 200 {
			t.Fatalf("status=%d", status)
		}
		return data
	}

	if s := state(); s["available"] != true || s["state"] != "off" || s["app_lock"] != false {
		t.Fatalf("預設: %v", s)
	}
	if polls, _, _, _ := bot.snapshot(); polls != 0 {
		t.Fatal("預設不該輪詢")
	}

	putTelegramButtons(t, base, token, true)
	eventually(t, "開始接收", func() bool { _, waiting, _, _ := bot.snapshot(); return waiting == 1 && state()["state"] == "ok" })

	// 重啟前的舊按鈕：什麼都不做，只告訴使用者已失效。
	bot.mu.Lock()
	bot.updates = `{"update_id":5,"callback_query":{"id":"c","from":{"id":123},"data":"perm:OLD:a"}}`
	bot.mu.Unlock()
	bot.pushed <- struct{}{}
	eventually(t, "回覆提示", func() bool {
		_, _, hints, _ := bot.snapshot()
		return len(hints) == 1 && hints[0] == "這個請求已處理或已失效"
	})

	enableAppLock(t, base, token)
	if s := state(); s["app_lock"] != true {
		t.Fatalf("鎖定後: %v", s)
	}

	putTelegramButtons(t, base, token, false)
	eventually(t, "停止接收", func() bool { _, waiting, _, _ := bot.snapshot(); return waiting == 0 && state()["state"] == "off" })
	before, _, _, _ := bot.snapshot()
	time.Sleep(100 * time.Millisecond)
	if after, _, _, _ := bot.snapshot(); after != before {
		t.Fatalf("關閉後仍在輪詢: %d → %d", before, after)
	}
}

func TestTelegramReceiverConflictRetries(t *testing.T) {
	old := telegramConflictRetry
	telegramConflictRetry = 30 * time.Millisecond
	t.Cleanup(func() { telegramConflictRetry = old }) // 先登記，伺服器關閉後才還原
	bot := usePollBot(t)
	bot.conflict = true
	base := startTestServer(t, tgButtonsConfig)
	token := loginForSecurityTest(t, base)
	putTelegramButtons(t, base, token, true)
	state := func() any {
		_, data := lockRequest(t, "GET", base+"/settings/telegram-buttons", token, nil)
		return data["state"]
	}
	eventually(t, "顯示衝突並重試", func() bool { polls, _, _, _ := bot.snapshot(); return polls >= 3 && state() == "conflict" })
	if _, _, _, methods := bot.snapshot(); strings.Contains(methods, "eleteWebhook") {
		t.Fatalf("不可刪除對方的 webhook: %s", methods)
	}
	bot.mu.Lock()
	bot.conflict = false
	bot.mu.Unlock()
	eventually(t, "衝突解除後恢復", func() bool { return state() == "ok" })
}

func TestTelegramButtonsWithoutBotToken(t *testing.T) {
	bot := usePollBot(t)
	base := startTestServer(t, "web:\n  password: security-test-password\n")
	token := loginForSecurityTest(t, base)
	putTelegramButtons(t, base, token, true)
	_, data := lockRequest(t, "GET", base+"/settings/telegram-buttons", token, nil)
	if data["available"] != false || data["state"] != "off" {
		t.Fatalf("%v", data)
	}
	if polls, _, _, _ := bot.snapshot(); polls != 0 {
		t.Fatal("沒有 token 不該輪詢")
	}
}
