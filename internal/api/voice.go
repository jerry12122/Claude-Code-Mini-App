package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/antigravity"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/stt"
)

const (
	maxRecording      = 10 << 20
	transcribeTimeout = 60 * time.Second
)

// voiceFailures 是辨識失敗代碼對應的狀態與說明。上游的 401 不能原樣回，前端會當成登入失效。
var voiceFailures = map[string]struct {
	status int
	msg    string
}{
	stt.CodeKeyRejected:   {502, "API key 無效，請到「設定 → 外掛 → 語音輸入」更新"},
	stt.CodeLoginRequired: {502, "請先在伺服器上登入 Antigravity"},
	stt.CodeModel:         {502, "這個模型目前不能用，請到「設定 → 外掛 → 語音輸入」換一個"},
	stt.CodeQuota:         {502, "辨識服務的額度不足"},
	stt.CodeBusy:          {503, "辨識服務忙線，請重試"},
	stt.CodeTimeout:       {504, "等太久沒有結果，請重試"},
	stt.CodeFailed:        {502, "辨識失敗，請重試"},
}

// VoiceHandler 是語音輸入的 API。只限擁有者，由路由掛的中介層把關。
type VoiceHandler struct {
	STT          *stt.Client
	Dictator     Dictator
	AgyInstalled func() bool
	db           *db.DB
}

// Dictator 是用 Antigravity 訂閱聽寫的部分。
type Dictator interface {
	Prepare(model string)
	Discard()
	Transcribe(ctx context.Context, model string, terms []string, audio []byte, mime string) (string, error)
	Shutdown()
}

func NewVoiceHandler(database *db.DB) *VoiceHandler {
	return &VoiceHandler{db: database, STT: stt.NewClient(), Dictator: antigravity.NewDictator(), AgyInstalled: antigravity.Installed}
}

// Prepare 處理 POST /voice/prepare：開始錄音時先啟動 agy，縮短講完後的等待。
func (h *VoiceHandler) Prepare(c *fiber.Ctx) error {
	s, err := h.db.VoiceSettings()
	if err == nil && s.Enabled && s.Provider == db.VoiceAntigravity && h.ready(s) {
		h.Dictator.Prepare(s.Antigravity.Model)
	}
	return c.SendStatus(fiber.StatusAccepted)
}

// CancelPrepare 處理 DELETE /voice/prepare：使用者取消錄音。
func (h *VoiceHandler) CancelPrepare(c *fiber.Ctx) error {
	h.Dictator.Discard()
	return c.SendStatus(fiber.StatusNoContent)
}

// Transcribe 處理 POST /voice/transcriptions。錄音只留在記憶體，日誌不記內容。
func (h *VoiceHandler) Transcribe(c *fiber.Ctx) error {
	// 先收完錄音再檢查：沒收完就回應會切斷連線，瀏覽器只看得到網路錯誤，看不到原因。
	audio, readErr := readRecording(c)
	s, err := h.db.VoiceSettings()
	if err != nil {
		return jsonErr(c, 500, "讀取語音設定失敗")
	}
	if !s.Enabled || !h.ready(s) {
		return voiceErr(c, 409, "voice_not_configured", "請到「設定 → 外掛 → 語音輸入」設定")
	}
	kind, _, err := mime.ParseMediaType(c.Get("Content-Type"))
	if err != nil || !stt.Supported(kind) {
		return voiceErr(c, 415, "voice_unsupported_type", "這個瀏覽器的錄音格式不支援")
	}
	if errors.Is(readErr, errRecordingTooLarge) {
		return voiceErr(c, 413, "voice_too_large", "錄音太長")
	}
	if readErr != nil {
		return jsonErr(c, 400, "錄音沒有傳完，請重試")
	}
	if len(audio) == 0 {
		return jsonErr(c, 400, "沒有錄到聲音")
	}

	ctx, cancel := context.WithTimeout(c.UserContext(), transcribeTimeout)
	defer cancel()
	start := time.Now()
	model, text, err := h.transcribe(ctx, s, audio, kind)
	ms := time.Since(start).Milliseconds()
	code := "ok"
	if err != nil {
		code = stt.CodeFailed
		var failed *stt.Error
		if errors.As(err, &failed) {
			code = failed.Code
		}
	}
	slog.Info("[voice] 辨識", "provider", s.Provider, "model", model, "ms", ms, "bytes", len(audio), "result", code)
	if err != nil {
		failure := voiceFailures[code]
		return voiceErr(c, failure.status, code, failure.msg)
	}
	if s.Taiwan {
		text = stt.Taiwan(text)
	}
	return c.JSON(fiber.Map{"text": text, "ms": ms})
}

// transcribe 只送到使用者選的服務，失敗時不換別家。
func (h *VoiceHandler) transcribe(ctx context.Context, s db.VoiceSettings, audio []byte, kind string) (model, text string, err error) {
	if s.Provider == db.VoiceAntigravity {
		model = s.Antigravity.Model
		text, err = h.Dictator.Transcribe(ctx, model, s.Vocabulary, audio, kind)
		return model, text, err
	}
	p, run := s.Gemini, h.STT.Gemini
	if s.Provider == db.VoiceOpenRouter {
		p, run = s.OpenRouter, h.STT.OpenRouter
	}
	text, err = run(ctx, stt.Request{Key: p.Key, Model: p.Model, Language: p.Language, Context: p.Context,
		Terms: s.Vocabulary, Audio: audio, MIME: kind})
	return p.Model, text, err
}

var errRecordingTooLarge = errors.New("recording too large")

func readRecording(c *fiber.Ctx) ([]byte, error) {
	var body io.Reader = c.Context().RequestBodyStream()
	if body == nil {
		body = bytes.NewReader(c.Body())
	}
	audio, err := io.ReadAll(io.LimitReader(body, maxRecording+1))
	if err == nil && len(audio) > maxRecording {
		_, _ = io.Copy(io.Discard, io.LimitReader(body, maxRecording)) // 超過不多就收完；再大就讓連線斷掉
		return nil, errRecordingTooLarge
	}
	return audio, err
}

func voiceErr(c *fiber.Ctx, status int, code, msg string) error {
	return c.Status(status).JSON(fiber.Map{"error": msg, "code": code})
}
