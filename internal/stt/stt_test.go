package stt

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testKey = "SECRET-KEY-1a2b"

type upstream struct {
	*Client
	calls atomic.Int32
	body  map[string]any
	head  http.Header
}

// newUpstream 依序回覆 replies（狀態碼與內容），最後一個重複使用。
func newUpstream(t *testing.T, replies ...any) *upstream {
	t.Helper()
	u := &upstream{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(u.calls.Add(1)) - 1
		raw, _ := io.ReadAll(r.Body)
		u.body, u.head = map[string]any{}, r.Header.Clone()
		_ = json.Unmarshal(raw, &u.body)
		i := min(n*2, len(replies)-2)
		w.WriteHeader(replies[i].(int))
		_, _ = io.WriteString(w, replies[i+1].(string))
	}))
	t.Cleanup(srv.Close)
	u.Client = NewClient()
	u.GeminiURL, u.OpenRouterURL, u.RetryWait = srv.URL, srv.URL, time.Millisecond
	u.ModelsURL = "http://127.0.0.1:0" // 連不上：模型能力未知
	return u
}

var testRequest = Request{Key: testKey, Model: "some/model", Language: "zh-TW", Context: "在 Codex 寫程式。",
	Terms: []string{"Codex", "README"}, Audio: []byte("sound"), MIME: "audio/mp4"}

const geminiOK = `{"steps":[{"content":[{"type":"text","text":" 先不要 "}]},{"content":[{"text":"commit "}]}]}`

func TestGeminiRequest(t *testing.T) {
	u := newUpstream(t, 200, geminiOK)
	text, err := u.Gemini(context.Background(), testRequest)
	if err != nil || text != "先不要 commit" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	want := map[string]any{"model": "some/model", "store": false,
		"input": []any{map[string]any{"type": "audio", "data": base64.StdEncoding.EncodeToString([]byte("sound")), "mime_type": "audio/mp4"}},
		"generation_config": map[string]any{"transcription_config": map[string]any{
			"custom_vocabulary": []any{"Codex", "README"}, "language_codes": []any{"zh-TW"}}}}
	if !reflect.DeepEqual(u.body, want) {
		t.Fatalf("body=%v", u.body)
	}
	if u.head.Get("x-goog-api-key") != testKey {
		t.Fatal("沒有帶 key")
	}

	r := testRequest
	r.Language, r.Terms = "", nil
	if _, err := u.Gemini(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if config := u.body["generation_config"].(map[string]any)["transcription_config"]; !reflect.DeepEqual(config, map[string]any{}) {
		t.Fatalf("空白語言與詞彙不該送出: %v", config)
	}
}

func TestOpenRouterRequest(t *testing.T) {
	u := newUpstream(t, 200, `{"text":" 先不要 commit "}`)
	text, err := u.OpenRouter(context.Background(), testRequest)
	if err != nil || text != "先不要 commit" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	want := map[string]any{"model": "some/model", "language": "zh-TW", "prompt": "在 Codex 寫程式。\nCodex、README",
		"input_audio": map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("sound")), "format": "m4a"}}
	if !reflect.DeepEqual(u.body, want) {
		t.Fatalf("能力未知時 body=%v", u.body)
	}
	if u.head.Get("Authorization") != "Bearer "+testKey {
		t.Fatal("沒有帶 key")
	}
	for mime, format := range map[string]string{"audio/webm": "webm", "audio/ogg": "ogg", "audio/wav": "wav"} {
		r := testRequest
		r.MIME, r.Language, r.Context, r.Terms = mime, "", "", nil
		if _, err := u.OpenRouter(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		if got := u.body["input_audio"].(map[string]any)["format"]; got != format {
			t.Errorf("%s format=%v", mime, got)
		}
		if _, ok := u.body["language"]; ok || u.body["prompt"] != nil {
			t.Errorf("空白欄位不該送出: %v", u.body)
		}
	}
}

func TestFailures(t *testing.T) {
	leak := `{"error":{"message":"` + testKey + ` Codex README"}}`
	gemini := func(u *upstream) (string, error) { return u.Gemini(context.Background(), testRequest) }
	router := func(u *upstream) (string, error) { return u.OpenRouter(context.Background(), testRequest) }
	for _, tc := range []struct {
		name    string
		run     func(*upstream) (string, error)
		replies []any
		code    string // 空白代表成功
		calls   int32
	}{
		{"429 後成功", router, []any{429, leak, 200, `{"text":"好"}`}, "", 2},
		{"503 後成功", gemini, []any{503, leak, 200, geminiOK}, "", 2},
		{"一直 429", router, []any{429, leak}, CodeBusy, 2},
		{"一直 503", gemini, []any{503, leak}, CodeBusy, 2},
		{"OpenRouter 401", router, []any{401, leak}, CodeKeyRejected, 1},
		{"Gemini 403", gemini, []any{403, leak}, CodeKeyRejected, 1},
		{"Gemini 無效 key 回 400", gemini, []any{400, `{"error":{"details":[{"reason":"API_KEY_INVALID"}]}}`}, CodeKeyRejected, 1},
		{"OpenRouter 餘額不足", router, []any{402, leak}, CodeQuota, 1},
		{"OpenRouter key 額度用完", router, []any{403, `{"error":{"message":"Key limit exceeded (total limit)"}}`}, CodeQuota, 1},
		{"Gemini 每日額度用完", gemini, []any{429, `{"error":{"details":[{"violations":[{"quotaId":"GenerateRequestsPerDayPerProjectPerModel-FreeTier"}]}]}}`}, CodeQuota, 1},
		{"400 不重試", router, []any{400, leak}, CodeFailed, 1},
		{"500 不重試", gemini, []any{500, leak}, CodeFailed, 1},
		{"OpenRouter 模型下架", router, []any{404, leak}, CodeModel, 1},
		{"OpenRouter 不認得模型", router, []any{400, `{"error":{"message":"foo/bar is not a valid model ID"}}`}, CodeModel, 1},
		{"Gemini 模型下架", gemini, []any{404, leak}, CodeModel, 1},
		{"轉址不跟", gemini, []any{302, ""}, CodeFailed, 1},
		{"內容不是 JSON", router, []any{200, "<html>"}, CodeFailed, 1},
		{"缺 text 欄位", router, []any{200, leak}, CodeFailed, 1},
		{"缺 steps 欄位", gemini, []any{200, leak}, CodeFailed, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := newUpstream(t, tc.replies...)
			_, err := tc.run(u)
			var e *Error
			if tc.code == "" && err != nil || tc.code != "" && (!errors.As(err, &e) || e.Code != tc.code) {
				t.Fatalf("err=%v，應為 %q", err, tc.code)
			}
			if n := u.calls.Load(); n != tc.calls {
				t.Fatalf("送了 %d 次，應為 %d", n, tc.calls)
			}
			if err != nil && (strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "README")) {
				t.Fatalf("錯誤洩漏內容: %v", err)
			}
		})
	}
}

func TestEmptyTranscript(t *testing.T) {
	for name, run := range map[string]func() (string, error){
		"openrouter": func() (string, error) {
			return newUpstream(t, 200, `{"text":"  "}`).OpenRouter(context.Background(), testRequest)
		},
		"gemini": func() (string, error) {
			return newUpstream(t, 200, `{"steps":[]}`).Gemini(context.Background(), testRequest)
		},
	} {
		if text, err := run(); text != "" || err != nil {
			t.Errorf("%s: text=%q err=%v", name, text, err)
		}
	}
}

func TestTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	c := NewClient()
	c.GeminiURL, c.OpenRouterURL, c.ModelsURL = srv.URL, srv.URL, srv.URL
	for name, run := range map[string]func(context.Context, Request) (string, error){"gemini": c.Gemini, "openrouter": c.OpenRouter} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		_, err := run(ctx, testRequest)
		cancel()
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeTimeout {
			t.Errorf("%s: err=%v", name, err)
		}
	}
	// 重試前的等待也算在時限內。
	u := newUpstream(t, 429, "")
	u.RetryWait = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	var e *Error
	if _, err := u.Gemini(ctx, testRequest); !errors.As(err, &e) || e.Code != CodeTimeout {
		t.Errorf("等待重試時逾時: err=%v", err)
	}
}
