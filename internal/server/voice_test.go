package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/stt"
)

const voiceTestConfig = "mcp_token: agent-token\nweb:\n  password: security-test-password\n"

// useVoiceHandler 讓這個測試啟動的伺服器改用假的辨識服務。
func useVoiceHandler(t *testing.T, change func(*api.VoiceHandler)) {
	t.Helper()
	original := newVoiceHandler
	newVoiceHandler = func(database *db.DB) *api.VoiceHandler {
		h := original(database)
		change(h)
		return h
	}
	t.Cleanup(func() { newVoiceHandler = original })
}

func TestVoiceSettings(t *testing.T) {
	installed := false
	useVoiceHandler(t, func(h *api.VoiceHandler) { h.AgyInstalled = func() bool { return installed } })
	base := startTestServer(t, voiceTestConfig)
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)
	get := func() map[string]any {
		t.Helper()
		status, got := m.do("GET", "/settings/voice", "", owner)
		if status != 200 {
			t.Fatalf("GET = %d %v", status, got)
		}
		return got
	}
	put := func(body string) map[string]any {
		t.Helper()
		status, got := m.do("PUT", "/settings/voice", body, owner)
		if status != 200 {
			t.Fatalf("PUT %.80s = %d %v", body, status, got)
		}
		return got
	}
	part := func(v map[string]any, name string) map[string]any { return v[name].(map[string]any) }

	got := get()
	if got["enabled"] != false || got["provider"] != "antigravity" || got["taiwan"] != true || got["ready"] != false {
		t.Fatalf("預設值=%v", got)
	}
	if a, g, o := part(got, "antigravity"), part(got, "gemini"), part(got, "openrouter"); a["model"] != "gemini-helium-low" || a["installed"] != false ||
		g["model"] != "gemini-transcribe-1" || g["language"] != "zh-TW" || g["keySet"] != false ||
		o["model"] != "qwen/qwen-audio-3.1-asr-flash" || o["language"] != "zh" || !strings.Contains(o["context"].(string), "Codex") {
		t.Fatalf("各服務預設值=%v", got)
	}
	if terms := got["vocabulary"].([]any); len(terms) != 17 || terms[0] != "Claude Code" {
		t.Fatalf("預設詞彙=%v", terms)
	}
	installed = true
	if got = get(); got["ready"] != true || part(got, "antigravity")["installed"] != true {
		t.Fatalf("裝了 agy 應可用: %v", got)
	}

	// 換服務、只改開關都不動其他值；key 只回末 4 碼。
	raw, _ := json.Marshal(put(`{"provider":"gemini","openrouter":{"language":"zh-TW"},"gemini":{"model":"gemini-x","apiKey":" secret-gemini-key-1a2b\n"}}`))
	if strings.Contains(string(raw), "secret-gemini") {
		t.Fatalf("回應含完整 key: %s", raw)
	}
	put(`{"provider":"openrouter","vocabulary":[" Codex ","","README","Codex"],"taiwan":false}`)
	got = put(`{"enabled":true}`)
	if g := part(got, "gemini"); g["model"] != "gemini-x" || g["language"] != "zh-TW" || g["keySet"] != true || g["keyLast4"] != "1a2b" {
		t.Fatalf("切換後 gemini=%v", g)
	}
	if o := part(got, "openrouter"); o["language"] != "zh-TW" {
		t.Fatalf("zh-TW 應可儲存: %v", o)
	}
	if got["enabled"] != true || got["provider"] != "openrouter" || got["ready"] != false || got["taiwan"] != false || fmt.Sprint(got["vocabulary"]) != "[Codex README]" {
		t.Fatalf("got=%v", got)
	}
	if got = put(`{"provider":"gemini","gemini":{"apiKey":""}}`); got["ready"] != true {
		t.Fatalf("key 留空應沿用: %v", got)
	}
	if g := part(put(`{"gemini":{"apiKey":"short"}}`), "gemini"); g["keySet"] != true || g["keyLast4"] != "" {
		t.Fatalf("太短的 key 不該露出末 4 碼: %v", g)
	}
	if got = put(`{"gemini":{"clearKey":true}}`); part(got, "gemini")["keySet"] != false || got["ready"] != false {
		t.Fatalf("移除 key 後=%v", got)
	}

	// 任何一欄不合格就整份不存。
	before, _ := json.Marshal(get())
	list := func(n, size int) string {
		terms := make([]string, n)
		for i := range terms {
			terms[i] = fmt.Sprintf("%s%03d", strings.Repeat("字", size-3), i)
		}
		raw, _ := json.Marshal(terms)
		return string(raw)
	}
	for body, field := range map[string]string{
		`{"provider":"off"}`:          "provider",
		`{"enabled":"yes"}`:           "",
		`[]`:                          "",
		`{"openrouter":{"model":""}}`: "openrouter.model",
		`{"openrouter":{"model":"` + strings.Repeat("a", 129) + `"}}`:    "openrouter.model",
		`{"antigravity":{"model":"a b"}}`:                                "antigravity.model",
		`{"gemini":{"language":"zh TW"}}`:                                "gemini.language",
		`{"gemini":{"language":"` + strings.Repeat("a", 36) + `"}}`:      "gemini.language",
		`{"openrouter":{"context":"` + strings.Repeat("字", 1001) + `"}}`: "openrouter.context",
		`{"openrouter":{"apiKey":"a b"}}`:                                "openrouter.apiKey",
		`{"openrouter":{"apiKey":"` + strings.Repeat("k", 513) + `"}}`:   "openrouter.apiKey",
		`{"vocabulary":` + list(201, 5) + `}`:                            "vocabulary",
		`{"vocabulary":` + list(1, 51) + `}`:                             "vocabulary",
		`{"vocabulary":["a\nb"]}`:                                        "vocabulary",
	} {
		body = strings.Replace(body, "{", `{"taiwan":true,`, 1) // 合格的欄位也不能先存
		status, got := m.do("PUT", "/settings/voice", body, owner)
		if status != 400 || field != "" && got["field"] != field {
			t.Errorf("PUT %.60s = %d %v，應為 400 %s", body, status, got, field)
		}
	}
	if after, _ := json.Marshal(get()); string(after) != string(before) {
		t.Fatalf("被拒絕的請求改動了設定:\n%s\n%s", before, after)
	}
	got = put(`{"openrouter":{"model":"qwen/qwen-audio-3.1-asr-flash","language":"","context":"` + strings.Repeat("字", 1000) + `"},"gemini":{"language":"zh"},"vocabulary":` + list(200, 50) + `}`)
	if len(got["vocabulary"].([]any)) != 200 || part(got, "openrouter")["language"] != "" {
		t.Fatalf("上限內的值應可儲存")
	}
}

func TestVoiceRoutesAreOwnerOnly(t *testing.T) {
	base := startTestServer(t, voiceTestConfig)
	m := mcpTestClient{t, base}
	owner := loginForSecurityTest(t, base)
	guest := joinAsEditor(t, m, owner)
	for _, route := range []string{"GET /settings/voice", "PUT /settings/voice", "GET /settings/voice/models",
		"POST /voice/prepare", "DELETE /voice/prepare", "POST /voice/transcriptions"} {
		method, path, _ := strings.Cut(route, " ")
		for name, tc := range map[string]struct {
			query, token string
			want         int
		}{"未登入": {"", "", 401}, "agent": {"", "agent-token", 403}, "訪客": {"?share=" + guest, "", 403}} {
			if status, got := m.do(method, path+tc.query, `{"enabled":true}`, tc.token); status != tc.want {
				t.Errorf("%s %s = %d %v，應為 %d", name, route, status, got, tc.want)
			}
		}
	}
	if _, got := m.do("GET", "/settings/voice", "", owner); got["enabled"] != false {
		t.Fatalf("被拒絕的請求改動了設定: %v", got)
	}
}

// joinAsEditor 建一個可輸入的分享並回傳訪客 token。
func joinAsEditor(t *testing.T, m mcpTestClient, owner string) string {
	t.Helper()
	_, sess := m.do("POST", "/sessions", `{"name":"shared","work_dir":"."}`, owner)
	id, _ := sess["id"].(string)
	_, share := m.do("POST", "/sessions/"+id+"/shares", `{"role":"editor","mode":"live"}`, owner)
	joined, _ := json.Marshal(map[string]any{"pin": share["pin"], "nickname": "guest"})
	_, guest := m.do("POST", fmt.Sprintf("/share/%v/join", share["token"]), string(joined), "")
	token, _ := guest["guest_token"].(string)
	if token == "" {
		t.Fatalf("加入分享失敗: %v %v", share, guest)
	}
	return token
}

// fakeVoice 同時扮演兩個 API 與 Antigravity，記下誰被叫到。
type fakeVoice struct {
	mu     sync.Mutex
	calls  []string
	audio  int
	terms  []string
	status int
	text   string
	err    error
}

func (f *fakeVoice) log(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeVoice) taken() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func (f *fakeVoice) Prepare(model string) { f.log("prepare " + model) }
func (f *fakeVoice) Discard()             { f.log("discard") }
func (f *fakeVoice) Shutdown()            { f.log("shutdown") }
func (f *fakeVoice) Transcribe(ctx context.Context, model string, terms []string, audio []byte, mime string) (string, error) {
	f.log("antigravity " + model + " " + mime)
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > time.Minute {
		f.log("沒有 60 秒時限")
	}
	f.audio, f.terms = len(audio), terms
	return f.text, f.err
}

func (f *fakeVoice) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Input []struct{ Data string }
		Audio struct{ Data string } `json:"input_audio"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if r.URL.Path == "/models" {
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, `{"data":[{"id":"a/b","name":"B","output_modalities":[{"supported_parameters":{"keyterms":{"max_items":5}}}]}]}`)
		return
	}
	f.log(strings.TrimPrefix(r.URL.Path, "/"))
	data := body.Audio.Data
	if len(body.Input) > 0 {
		data = body.Input[0].Data
	}
	raw, _ := base64.StdEncoding.DecodeString(data)
	f.audio = len(raw)
	w.WriteHeader(f.status)
	if f.status != 200 {
		_, _ = io.WriteString(w, "UPSTREAM-SECRET")
		return
	}
	text, _ := json.Marshal(f.text)
	_, _ = fmt.Fprintf(w, `{"text":%s,"steps":[{"content":[{"text":%s}]}]}`, text, text)
}

func startVoiceServer(t *testing.T) (mcpTestClient, string, *fakeVoice) {
	t.Helper()
	fake := &fakeVoice{status: 200, text: "额度快满了"}
	upstream := httptest.NewServer(fake)
	t.Cleanup(upstream.Close)
	useVoiceHandler(t, func(h *api.VoiceHandler) {
		h.STT.GeminiURL, h.STT.OpenRouterURL, h.STT.ModelsURL = upstream.URL+"/gemini", upstream.URL+"/openrouter", upstream.URL+"/models"
		h.STT.RetryWait = time.Millisecond
		h.Dictator, h.AgyInstalled = fake, func() bool { return true }
	})
	m := mcpTestClient{t, startTestServer(t, voiceTestConfig)}
	return m, loginForSecurityTest(t, m.base), fake
}

func sendRecording(t *testing.T, base, token, mime string, body []byte) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest("POST", base+"/voice/transcriptions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got map[string]any
	_ = json.NewDecoder(res.Body).Decode(&got)
	return res.StatusCode, got
}

const voiceKeys = `"gemini":{"apiKey":"GEMINI-SECRET-KEY"},"openrouter":{"apiKey":"ROUTER-SECRET-KEY"}`

func TestVoiceTranscription(t *testing.T) {
	m, owner, fake := startVoiceServer(t)
	send := func(mime string, size int) (int, map[string]any) {
		return sendRecording(t, m.base, owner, mime, bytes.Repeat([]byte("a"), size))
	}
	put := func(body string) {
		t.Helper()
		if status, got := m.do("PUT", "/settings/voice", body, owner); status != 200 {
			t.Fatalf("PUT = %d %v", status, got)
		}
	}

	// 沒開啟時一律拒絕，也不預先啟動程序。
	put(`{` + voiceKeys + `}`)
	// 用幾 MB 的錄音測：沒收完就回應會切斷連線，前端看不到原因。
	if status, got := send("audio/mp4", 4<<20); status != 409 || got["code"] != "voice_not_configured" {
		t.Fatalf("關閉時 = %d %v", status, got)
	}
	if status, _ := m.do("POST", "/voice/prepare", "", owner); status != 202 {
		t.Fatalf("prepare = %d", status)
	}
	if calls := fake.taken(); len(calls) != 0 {
		t.Fatalf("關閉時叫了 %v", calls)
	}

	for provider, want := range map[string]string{"antigravity": "antigravity gemini-helium-low audio/mp4", "gemini": "gemini", "openrouter": "openrouter"} {
		put(`{"enabled":true,"taiwan":true,"provider":"` + provider + `"}`)
		status, got := send("audio/mp4; codecs=mp4a.40.2", 200<<10) // 超過一般請求的 64 KiB
		if _, ok := got["ms"].(float64); status != 200 || got["text"] != "額度快滿了" || !ok {
			t.Fatalf("%s = %d %v", provider, status, got)
		}
		if calls := fake.taken(); !slices.Equal(calls, []string{want}) || fake.audio != 200<<10 {
			t.Fatalf("%s 叫了 %v，收到 %d bytes", provider, calls, fake.audio)
		}
		// 只有 Antigravity 需要預備。
		m.do("POST", "/voice/prepare", "", owner)
		wantPrepare := []string(nil)
		if provider == "antigravity" {
			wantPrepare = []string{"prepare gemini-helium-low"}
		}
		if calls := fake.taken(); !slices.Equal(calls, wantPrepare) {
			t.Fatalf("%s 預備叫了 %v", provider, calls)
		}
	}
	if status, _ := m.do("DELETE", "/voice/prepare", "", owner); status != 204 || !slices.Equal(fake.taken(), []string{"discard"}) {
		t.Fatalf("取消預備 = %d", status)
	}
	put(`{"taiwan":false}`)
	if _, got := send("audio/webm;codecs=opus", 10); got["text"] != "额度快满了" {
		t.Fatalf("關閉正體轉換時 = %v", got)
	}
	fake.taken()

	for name, tc := range map[string]struct {
		mime string
		size int
		want int
	}{
		"剛好 10 MiB":   {"audio/ogg", 10 << 20, 200},
		"超過 10 MiB":   {"audio/ogg", 10<<20 + 1, 413},
		"影片":          {"video/mp4", 10, 415},
		"沒有格式":        {"", 10, 415},
		"格式不能解析":      {"audio/mp4;;=", 10, 415},
		"空的錄音":        {"audio/wav", 0, 400},
		"大小寫與 params": {"Audio/WAV; rate=1", 10, 200},
	} {
		status, got := send(tc.mime, tc.size)
		calls := fake.taken()
		if status != tc.want || (len(calls) > 0) != (tc.want == 200) {
			t.Errorf("%s = %d %v，應為 %d；叫了 %v", name, status, got, tc.want, calls)
		}
	}
	if status, _ := m.do("PUT", "/settings/voice", `{"x":"`+strings.Repeat("a", 65<<10)+`"}`, owner); status != 413 {
		t.Errorf("其他路由的上限不該改變: %d", status)
	}
}

func TestVoiceTranscriptionFailures(t *testing.T) {
	m, owner, fake := startVoiceServer(t)
	var logs bytes.Buffer
	var mu sync.Mutex
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return logs.Write(p)
	}), &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	m.do("PUT", "/settings/voice", `{"enabled":true,"provider":"openrouter","vocabulary":["祕密詞"],`+voiceKeys+`}`, owner)
	for _, tc := range []struct {
		upstream, status int
		code             string
		calls            int
	}{
		{401, 502, "voice_key_rejected", 1},
		{402, 502, "voice_quota", 1},
		{404, 502, "voice_model_unavailable", 1},
		{429, 503, "voice_busy", 2},
		{200, 200, "", 1},
	} {
		fake.status = tc.upstream
		status, got := sendRecording(t, m.base, owner, "audio/mp4", []byte("sound"))
		code, _ := got["code"].(string)
		if status != tc.status || code != tc.code || strings.Contains(fmt.Sprint(got), "SECRET") {
			t.Errorf("上游 %d → %d %v，應為 %d %s", tc.upstream, status, got, tc.status, tc.code)
		}
		if calls := fake.taken(); len(calls) != tc.calls || calls[0] != "openrouter" { // 也不能改送別家
			t.Errorf("上游 %d 叫了 %v", tc.upstream, calls)
		}
	}
	m.do("PUT", "/settings/voice", `{"provider":"antigravity"}`, owner)
	for code, want := range map[string]int{stt.CodeLoginRequired: 502, stt.CodeTimeout: 504, stt.CodeFailed: 502} {
		fake.err = &stt.Error{Code: code}
		if status, got := sendRecording(t, m.base, owner, "audio/mp4", []byte("sound")); status != want || got["code"] != code || got["error"] == "" {
			t.Errorf("%s = %d %v", code, status, got)
		}
		if calls := fake.taken(); len(calls) != 1 {
			t.Errorf("%s 叫了 %v，不該重試或換服務", code, calls)
		}
	}
	// 上游的 401 不會變成登入失效。
	if status, _ := m.do("GET", "/settings/voice", "", owner); status != 200 {
		t.Fatalf("登入應仍有效: %d", status)
	}
	mu.Lock()
	defer mu.Unlock()
	if out := logs.String(); !strings.Contains(out, "voice_quota") || !strings.Contains(out, "openrouter") {
		t.Fatalf("日誌缺少服務與結果: %s", out)
	}
	for _, private := range []string{"額度快滿了", "额度快满了", "祕密詞", "SECRET", "我在 Codex"} {
		if strings.Contains(logs.String(), private) {
			t.Errorf("日誌含有 %q", private)
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// 未登入的大檔要在讀完內容之前就拒絕。
func TestVoiceAuthRunsBeforeReadingBody(t *testing.T) {
	m, _, fake := startVoiceServer(t)
	conn, err := net.Dial("tcp", strings.TrimPrefix(m.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	// 宣告 9 MiB，只送一小段；若伺服器先讀內容，會一直等下去。
	_, _ = fmt.Fprintf(conn, "POST /voice/transcriptions HTTP/1.1\r\nHost: x\r\nContent-Type: audio/mp4\r\nContent-Length: %d\r\n\r\n%s", 9<<20, strings.Repeat("a", 70<<10))
	head := make([]byte, 12)
	if _, err := io.ReadFull(conn, head); err != nil || string(head) != "HTTP/1.1 401" {
		t.Fatalf("head=%q err=%v", head, err)
	}
	if calls := fake.taken(); len(calls) != 0 {
		t.Fatalf("叫了 %v", calls)
	}
}

func TestVoiceModels(t *testing.T) {
	m, owner, fake := startVoiceServer(t)
	fake.status = 500
	if status, _ := m.do("GET", "/settings/voice/models", "", owner); status != 502 {
		t.Fatalf("拿不到清單 = %d，應為 502", status)
	}
	m, owner, _ = startVoiceServer(t)
	status, got := m.do("GET", "/settings/voice/models", "", owner)
	if status != 200 || fmt.Sprint(got["models"]) != "[map[id:a/b keyterms:5 name:B]]" {
		t.Fatalf("清單 = %d %v", status, got)
	}
}

func TestVoiceStopsWithServer(t *testing.T) {
	fake := &fakeVoice{}
	t.Run("server", func(t *testing.T) {
		useVoiceHandler(t, func(h *api.VoiceHandler) { h.Dictator = fake })
		loginForSecurityTest(t, startTestServer(t, voiceTestConfig)) // 等伺服器真的開始服務再關
	})
	if calls := fake.taken(); !slices.Equal(calls, []string{"shutdown"}) {
		t.Fatalf("伺服器關閉後 = %v", calls)
	}
}
