// Package stt 把錄音交給雲端辨識服務並取回文字。只在記憶體處理，不寫檔，也不記錄內容。
package stt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// 失敗代碼，直接當成 API 的 code 回給前端。
const (
	CodeKeyRejected   = "voice_key_rejected"
	CodeLoginRequired = "voice_login_required"
	CodeModel         = "voice_model_unavailable"
	CodeQuota         = "voice_quota"
	CodeBusy          = "voice_busy"
	CodeTimeout       = "voice_timeout"
	CodeFailed        = "voice_failed"
)

// Error 只帶代碼。上游的回應可能重複詞彙或 key，不放進錯誤訊息。
type Error struct{ Code string }

func (e *Error) Error() string { return "speech to text failed: " + e.Code }

// Request 是一次辨識。Audio 依 MIME 原樣送出。
type Request struct {
	Key, Model, Language string
	Context              string // 只有 OpenRouter 使用
	Terms                []string
	Audio                []byte
	MIME                 string // 不含參數，例如 audio/mp4
}

// Client 呼叫固定的 API 主機；測試才會改網址與等待時間。
type Client struct {
	GeminiURL, OpenRouterURL, ModelsURL string
	RetryWait                           time.Duration
	http                                *http.Client
	now                                 func() time.Time
	models                              modelCache
}

// NewClient 回傳正式環境用的設定。
func NewClient() *Client {
	return &Client{
		GeminiURL:     "https://generativelanguage.googleapis.com/v1beta/interactions",
		OpenRouterURL: "https://openrouter.ai/api/v1/audio/transcriptions",
		ModelsURL:     "https://openrouter.ai/api/v1/audio/transcriptions/models",
		RetryWait:     time.Second,
		now:           time.Now,
		// 不跟轉址：錄音與 key 只能送到上面的主機。
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// Gemini 以 Gemini API 辨識。
func (c *Client) Gemini(ctx context.Context, r Request) (string, error) {
	config := map[string]any{}
	if len(r.Terms) > 0 {
		config["custom_vocabulary"] = r.Terms
	}
	if r.Language != "" {
		config["language_codes"] = []string{r.Language}
	}
	raw, err := c.post(ctx, c.GeminiURL, http.Header{"X-Goog-Api-Key": {r.Key}}, map[string]any{
		"model":             r.Model,
		"store":             false,
		"input":             []any{map[string]any{"type": "audio", "data": r.Audio, "mime_type": r.MIME}},
		"generation_config": map[string]any{"transcription_config": config},
	})
	if err != nil {
		return "", err
	}
	var out struct {
		Steps *[]struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"steps"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Steps == nil {
		return "", &Error{CodeFailed}
	}
	var text strings.Builder
	for _, step := range *out.Steps {
		for _, part := range step.Content {
			text.WriteString(part.Text)
		}
	}
	return strings.TrimSpace(text.String()), nil
}

// audioFormats 是 OpenRouter 的格式名稱，同時是可接受的錄音格式清單。
var audioFormats = map[string]string{"audio/mp4": "m4a", "audio/webm": "webm", "audio/ogg": "ogg", "audio/wav": "wav"}

// Supported 回報錄音格式（不含參數）能不能辨識。
func Supported(mime string) bool { return audioFormats[mime] != "" }

// OpenRouter 以 OpenRouter 辨識。
func (c *Client) OpenRouter(ctx context.Context, r Request) (string, error) {
	body := map[string]any{"model": r.Model, "input_audio": map[string]any{"data": r.Audio, "format": audioFormats[r.MIME]}}
	if r.Language != "" {
		body["language"] = r.Language
	}
	prompt := []string{}
	if r.Context != "" {
		prompt = append(prompt, r.Context)
	}
	if len(r.Terms) > 0 {
		if limit := c.keyterms(ctx, r.Model); limit > 0 {
			body["keyterms"] = r.Terms[:min(limit, len(r.Terms))]
		} else {
			prompt = append(prompt, strings.Join(r.Terms, "、"))
		}
	}
	if len(prompt) > 0 {
		body["prompt"] = strings.Join(prompt, "\n")
	}
	raw, err := c.post(ctx, c.OpenRouterURL, http.Header{"Authorization": {"Bearer " + r.Key}}, body)
	if err != nil {
		return "", err
	}
	var out struct {
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &out) != nil || out.Text == nil {
		return "", &Error{CodeFailed}
	}
	return strings.TrimSpace(*out.Text), nil
}

// post 送出 JSON；忙線（429、503）時等一下再試一次，其他失敗不重試。
func (c *Client) post(ctx context.Context, url string, header http.Header, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, &Error{CodeFailed}
	}
	raw, err := c.postOnce(ctx, url, header, payload)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeBusy {
		return raw, err
	}
	select {
	case <-ctx.Done():
		return nil, &Error{CodeTimeout}
	case <-time.After(c.RetryWait):
	}
	return c.postOnce(ctx, url, header, payload)
}

func (c *Client) postOnce(ctx context.Context, url string, header http.Header, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, &Error{CodeFailed}
	}
	req.Header = header.Clone()
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, transportError(ctx)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, transportError(ctx)
	}
	if res.StatusCode != http.StatusOK {
		return nil, &Error{failureCode(res.StatusCode, string(raw))}
	}
	return raw, nil
}

func transportError(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{CodeTimeout}
	}
	return &Error{CodeFailed}
}

// failureCode 把上游狀態轉成代碼。內容只用來分辨兩家服務沒有用狀態碼區分的情況。
func failureCode(status int, body string) string {
	switch {
	case status == http.StatusPaymentRequired,
		status == http.StatusForbidden && strings.Contains(body, "Key limit exceeded"), // OpenRouter key 的額度上限
		status == http.StatusTooManyRequests && strings.Contains(body, "PerDay"):       // Gemini 每日額度，重試也沒用
		return CodeQuota
	case status == http.StatusUnauthorized, status == http.StatusForbidden,
		status == http.StatusBadRequest && strings.Contains(body, "API_KEY_INVALID"): // Gemini 對無效 key 回 400
		return CodeKeyRejected
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable:
		return CodeBusy
	case status == http.StatusNotFound,
		status == http.StatusBadRequest && strings.Contains(body, "not a valid model ID"): // OpenRouter 不認得的模型
		return CodeModel
	}
	return CodeFailed
}
