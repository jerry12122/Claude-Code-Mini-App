package api

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

const (
	maxVoiceLanguage = 35
	maxVoiceContext  = 1000
	maxVoiceTerms    = 200
	maxVoiceTerm     = 50
)

var (
	voiceModelRE    = regexp.MustCompile(`^[A-Za-z0-9._:/~-]{1,128}$`)
	voiceLanguageRE = regexp.MustCompile(`^([A-Za-z0-9]+(-[A-Za-z0-9]+)*)?$`)
	voiceKeyRE      = regexp.MustCompile(`^[\x21-\x7e]{1,512}$`) // 會放進 HTTP 標頭，只收可見的 ASCII
)

// voiceFieldError 指出哪一欄不合格，前端用來標示欄位。
type voiceFieldError struct{ field, msg string }

func (e *voiceFieldError) Error() string { return e.msg }

// voicePatch 是 PUT 的內容；沒帶的欄位維持原值。
type voicePatch struct {
	Enabled     *bool               `json:"enabled"`
	Provider    *string             `json:"provider"`
	Antigravity *voiceProviderPatch `json:"antigravity"`
	Gemini      *voiceProviderPatch `json:"gemini"`
	OpenRouter  *voiceProviderPatch `json:"openrouter"`
	Vocabulary  *[]string           `json:"vocabulary"`
	Taiwan      *bool               `json:"taiwan"`
}

type voiceProviderPatch struct {
	Model    *string `json:"model"`
	Language *string `json:"language"`
	Context  *string `json:"context"`
	APIKey   string  `json:"apiKey"` // 空白代表沿用
	ClearKey bool    `json:"clearKey"`
}

func (p *voicePatch) apply(s *db.VoiceSettings) error {
	if p.Enabled != nil {
		s.Enabled = *p.Enabled
	}
	if p.Taiwan != nil {
		s.Taiwan = *p.Taiwan
	}
	if p.Provider != nil {
		if !slices.Contains([]string{db.VoiceAntigravity, db.VoiceGemini, db.VoiceOpenRouter}, *p.Provider) {
			return &voiceFieldError{"provider", "沒有這個辨識服務"}
		}
		s.Provider = *p.Provider
	}
	if p.Antigravity != nil && p.Antigravity.Model != nil { // 其他欄位對 Antigravity 沒有意義
		only := &voiceProviderPatch{Model: p.Antigravity.Model}
		if err := only.apply(db.VoiceAntigravity, &s.Antigravity); err != nil {
			return err
		}
	}
	if err := p.Gemini.apply(db.VoiceGemini, &s.Gemini); err != nil {
		return err
	}
	if err := p.OpenRouter.apply(db.VoiceOpenRouter, &s.OpenRouter); err != nil {
		return err
	}
	if p.Vocabulary != nil {
		terms, err := voiceTerms(*p.Vocabulary)
		if err != nil {
			return err
		}
		s.Vocabulary = terms
	}
	return nil
}

func (p *voiceProviderPatch) apply(name string, s *db.VoiceProvider) error {
	if p == nil {
		return nil
	}
	if p.Model != nil {
		if s.Model = strings.TrimSpace(*p.Model); !voiceModelRE.MatchString(s.Model) {
			return &voiceFieldError{name + ".model", "模型名稱不正確，最多 128 個字元，不能有空白"}
		}
	}
	if p.Language != nil {
		if s.Language = strings.TrimSpace(*p.Language); len(s.Language) > maxVoiceLanguage || !voiceLanguageRE.MatchString(s.Language) {
			return &voiceFieldError{name + ".language", "語言代碼不正確，例如 zh 或 zh-TW，留空代表自動偵測"}
		}
	}
	if p.Context != nil {
		if s.Context = strings.TrimSpace(*p.Context); utf8.RuneCountInString(s.Context) > maxVoiceContext {
			return &voiceFieldError{name + ".context", "情境句最多 1000 字"}
		}
	}
	if p.ClearKey {
		s.Key = ""
	}
	if key := strings.TrimSpace(p.APIKey); key != "" {
		if !voiceKeyRE.MatchString(key) {
			return &voiceFieldError{name + ".apiKey", "API key 格式不正確，不能有空白，最多 512 個字元"}
		}
		s.Key = key
	}
	return nil
}

// voiceTerms 去掉空白與重複的詞。
func voiceTerms(in []string) ([]string, error) {
	out := []string{}
	for _, term := range in {
		term = strings.TrimSpace(term)
		if term == "" || slices.Contains(out, term) {
			continue
		}
		if utf8.RuneCountInString(term) > maxVoiceTerm || strings.ContainsFunc(term, unicode.IsControl) {
			return nil, &voiceFieldError{"vocabulary", "每個專有名詞最多 50 字，一行一個"}
		}
		if out = append(out, term); len(out) > maxVoiceTerms {
			return nil, &voiceFieldError{"vocabulary", "專有名詞最多 200 個"}
		}
	}
	return out, nil
}

// view 是給前端的設定：key 只回有沒有設定與末 4 碼。
func (h *VoiceHandler) view(s db.VoiceSettings) fiber.Map {
	provider := func(p db.VoiceProvider) fiber.Map {
		last4 := ""
		if len(p.Key) >= 12 { // 太短的 key 露出 4 碼就洩漏太多
			last4 = p.Key[len(p.Key)-4:]
		}
		return fiber.Map{"model": p.Model, "language": p.Language, "keySet": p.Key != "", "keyLast4": last4}
	}
	openrouter := provider(s.OpenRouter)
	openrouter["context"] = s.OpenRouter.Context
	return fiber.Map{
		"enabled": s.Enabled, "provider": s.Provider, "ready": h.ready(s),
		"antigravity": fiber.Map{"model": s.Antigravity.Model, "installed": h.AgyInstalled()},
		"gemini":      provider(s.Gemini), "openrouter": openrouter,
		"vocabulary": s.Vocabulary, "taiwan": s.Taiwan,
	}
}

// ready 回報所選服務能不能用，不看開關。agy 是否已登入要到使用時才知道。
func (h *VoiceHandler) ready(s db.VoiceSettings) bool {
	switch s.Provider {
	case db.VoiceAntigravity:
		return h.AgyInstalled()
	case db.VoiceGemini:
		return s.Gemini.Key != ""
	case db.VoiceOpenRouter:
		return s.OpenRouter.Key != ""
	}
	return false
}

// GetSettings 處理 GET /settings/voice。
func (h *VoiceHandler) GetSettings(c *fiber.Ctx) error {
	s, err := h.db.VoiceSettings()
	if err != nil {
		return jsonErr(c, 500, "讀取語音設定失敗")
	}
	return c.JSON(h.view(s))
}

// PutSettings 處理 PUT /settings/voice；任何一欄不合格就完全不存。
func (h *VoiceHandler) PutSettings(c *fiber.Ctx) error {
	var patch voicePatch
	if err := json.Unmarshal(c.Body(), &patch); err != nil {
		return jsonErr(c, 400, "設定格式不正確")
	}
	s, err := h.db.UpdateVoiceSettings(patch.apply)
	var field *voiceFieldError
	if errors.As(err, &field) {
		return c.Status(400).JSON(fiber.Map{"error": field.msg, "field": field.field})
	}
	if err != nil {
		return jsonErr(c, 500, "語音設定沒有儲存")
	}
	return c.JSON(h.view(s))
}

// Models 處理 GET /settings/voice/models：OpenRouter 的轉錄模型。
func (h *VoiceHandler) Models(c *fiber.Ctx) error {
	list, err := h.STT.Models(c.UserContext())
	if err != nil {
		return jsonErr(c, 502, "拿不到 OpenRouter 的模型清單")
	}
	return c.JSON(fiber.Map{"models": list})
}
