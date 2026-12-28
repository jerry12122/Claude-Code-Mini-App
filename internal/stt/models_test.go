package stt

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

const modelList = `{"data":[
	{"id":"a/terms","name":"Terms","output_modalities":[{"type":"transcription","supported_parameters":{"keyterms":{"type":"array","max_items":2}}}]},
	{"id":"b/plain","name":"Plain","output_modalities":[{"type":"transcription","supported_parameters":{}}]}]}`

func newModelServer(t *testing.T, status *atomic.Int32) (*Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Error("公開清單不該帶 key")
		}
		w.WriteHeader(int(status.Load()))
		_, _ = io.WriteString(w, modelList)
	}))
	t.Cleanup(srv.Close)
	c := NewClient()
	c.ModelsURL = srv.URL
	return c, &calls
}

func TestModelsAreCachedForADay(t *testing.T) {
	var status atomic.Int32
	status.Store(200)
	c, calls := newModelServer(t, &status)
	now := time.Now()
	c.now = func() time.Time { return now }
	want := []Model{{"a/terms", "Terms", 2}, {"b/plain", "Plain", 0}}
	for _, step := range []struct {
		after time.Duration
		calls int32
	}{{0, 1}, {23 * time.Hour, 1}, {2 * time.Hour, 2}} {
		now = now.Add(step.after)
		if got, err := c.Models(context.Background()); err != nil || !reflect.DeepEqual(got, want) || calls.Load() != step.calls {
			t.Fatalf("got=%v err=%v calls=%d，應為 %d", got, err, calls.Load(), step.calls)
		}
	}
	// 過期後拿不到新的，就繼續用舊的。
	now = now.Add(25 * time.Hour)
	status.Store(500)
	if got, err := c.Models(context.Background()); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

func TestModelsFailure(t *testing.T) {
	var status atomic.Int32
	status.Store(500)
	c, calls := newModelServer(t, &status)
	now := time.Now()
	c.now = func() time.Time { return now }
	for range 2 {
		if _, err := c.Models(context.Background()); err == nil {
			t.Fatal("清單拿不到時應回錯誤")
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("剛失敗過不該馬上再抓，抓了 %d 次", calls.Load())
	}
	status.Store(200)
	now = now.Add(2 * time.Minute)
	if got, err := c.Models(context.Background()); err != nil || len(got) != 2 {
		t.Fatalf("之後應恢復: %v %v", got, err)
	}
}

func TestOpenRouterHintsFollowModelSupport(t *testing.T) {
	var status atomic.Int32
	status.Store(200)
	for _, tc := range []struct {
		model  string
		status int32
		terms  []string
		key    any
		prompt any
	}{
		{"a/terms", 200, []string{"Codex", "README"}, []any{"Codex", "README"}, "在 Codex 寫程式。"},
		{"a/terms", 200, []string{"Codex", "README", "diff"}, []any{"Codex", "README"}, "在 Codex 寫程式。"}, // 超過模型上限只送前面的
		{"a/terms", 200, nil, nil, "在 Codex 寫程式。"},
		{"b/plain", 200, []string{"Codex", "README"}, nil, "在 Codex 寫程式。\nCodex、README"},
		{"c/unknown", 200, []string{"Codex", "README"}, nil, "在 Codex 寫程式。\nCodex、README"},
		{"a/terms", 500, []string{"Codex", "README"}, nil, "在 Codex 寫程式。\nCodex、README"},
	} {
		status.Store(tc.status)
		c, _ := newModelServer(t, &status)
		u := newUpstream(t, 200, `{"text":"好"}`)
		u.ModelsURL = c.ModelsURL
		r := testRequest
		r.Model, r.Terms = tc.model, tc.terms
		if _, err := u.OpenRouter(context.Background(), r); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(u.body["keyterms"], tc.key) || u.body["prompt"] != tc.prompt {
			t.Errorf("%s（清單 %d）: keyterms=%v prompt=%q", tc.model, tc.status, u.body["keyterms"], u.body["prompt"])
		}
	}
}
