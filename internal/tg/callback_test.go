package tg

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestButtonMessageRequests(t *testing.T) {
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got[strings.TrimPrefix(r.URL.Path, "/bot"+testToken+"/")] = string(body)
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":77}}`)
	}))
	defer srv.Close()
	useAPI(t, srv.URL)

	id, err := SendButtons(testToken, 42, "*不是* <b>格式</b>", []Button{{Text: "拒絕", Data: "perm:x:d"}})
	if err != nil || id != 77 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if err := EditText(testToken, 42, 77, "完成"); err != nil {
		t.Fatal(err)
	}
	if err := AnswerCallback(context.Background(), testToken, "cb", "已允許"); err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Text   string `json:"text"`
		Mode   string `json:"parse_mode"`
		Markup struct {
			Rows [][]Button `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	if err := json.Unmarshal([]byte(got["sendMessage"]), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Mode != "" || sent.Text != "*不是* <b>格式</b>" || len(sent.Markup.Rows) != 1 || sent.Markup.Rows[0][0].Data != "perm:x:d" {
		t.Fatalf("要以純文字送出: %s", got["sendMessage"])
	}
	if !strings.Contains(got["editMessageText"], `"inline_keyboard":[]`) || !strings.Contains(got["editMessageText"], `"message_id":77`) {
		t.Fatalf("修改時要拿掉按鈕: %s", got["editMessageText"])
	}
	if !strings.Contains(got["answerCallbackQuery"], `"callback_query_id":"cb"`) {
		t.Fatalf("提示: %s", got["answerCallbackQuery"])
	}
}

func TestPollCallbacks(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = io.WriteString(w, `{"ok":true,"result":[
			{"update_id":10,"callback_query":{"id":"a","from":{"id":5},"data":"perm:x:a"}},
			{"update_id":11,"message":{"text":"不該收到"}}]}`)
	}))
	defer srv.Close()
	useAPI(t, srv.URL)
	cbs, next, err := PollCallbacks(context.Background(), testToken, 3, 50*time.Second)
	if err != nil || next != 12 || len(cbs) != 1 || cbs[0] != (Callback{ID: "a", UserID: 5, Data: "perm:x:a"}) {
		t.Fatalf("cbs=%+v next=%d err=%v", cbs, next, err)
	}
	for _, want := range []string{`"offset":3`, `"timeout":50`, `"allowed_updates":["callback_query"]`} {
		if !strings.Contains(body, want) {
			t.Errorf("getUpdates 缺少 %s: %s", want, body)
		}
	}
}

func TestPollCallbacksErrors(t *testing.T) {
	conflict := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "conflict "+r.URL.Path, http.StatusConflict)
	}))
	defer conflict.Close()
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad "+r.URL.Path, http.StatusBadGateway)
	}))
	defer echo.Close()
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer slow.Close()
	defer close(release)
	dead := httptest.NewServer(nil)
	dead.Close()

	for name, tc := range map[string]struct {
		url      string
		conflict bool
	}{"409": {conflict.URL, true}, "502": {echo.URL, false}, "逾時": {slow.URL, false}, "連不上": {dead.URL, false}} {
		useAPI(t, tc.url)
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, next, err := PollCallbacks(ctx, testToken, 9, 0)
		cancel()
		if err == nil || next != 9 || errors.Is(err, ErrConflict) != tc.conflict {
			t.Errorf("%s: next=%d err=%v", name, next, err)
		}
		if err != nil && strings.Contains(err.Error(), testToken) {
			t.Errorf("%s: 錯誤帶出 token", name)
		}
	}
}
