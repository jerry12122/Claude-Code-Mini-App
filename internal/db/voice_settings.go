package db

import (
	"database/sql"
	"encoding/json"
	"errors"
)

const settingKeyVoice = "voice"

// 語音輸入可選的辨識服務。
const (
	VoiceAntigravity = "antigravity"
	VoiceGemini      = "gemini"
	VoiceOpenRouter  = "openrouter"
)

// VoiceSettings 是語音輸入設定。Key 以明文存在本機資料庫，不可直接回給前端。
type VoiceSettings struct {
	Enabled     bool          `json:"enabled"`
	Provider    string        `json:"provider"`
	Antigravity VoiceProvider `json:"antigravity"`
	Gemini      VoiceProvider `json:"gemini"`
	OpenRouter  VoiceProvider `json:"openrouter"`
	Vocabulary  []string      `json:"vocabulary"`
	Taiwan      bool          `json:"taiwan"`
}

// VoiceProvider 是一個服務的設定；用不到的欄位留空。
type VoiceProvider struct {
	Model    string `json:"model"`
	Language string `json:"language,omitempty"`
	Context  string `json:"context,omitempty"`
	Key      string `json:"key,omitempty"`
}

func defaultVoiceSettings() VoiceSettings {
	return VoiceSettings{
		Provider:    VoiceAntigravity,
		Antigravity: VoiceProvider{Model: "gemini-helium-low"},
		Gemini:      VoiceProvider{Model: "gemini-transcribe-1", Language: "zh-TW"},
		OpenRouter: VoiceProvider{Model: "qwen/qwen-audio-3.1-asr-flash", Language: "zh",
			Context: "我在 Codex 裡用 Sonnet 和 Opus 寫程式。改完 README 和 CHANGELOG 後先看 diff，再 commit、送 PR，等 CI 跑完。這個 plugin 外掛有 bug，在 Safari 會逾時。"},
		Vocabulary: []string{"Claude Code", "Codex", "Sonnet", "Opus", "Safari", "plugin", "bug", "PR", "CI", "commit", "diff",
			"README", "CHANGELOG", "逾時", "外掛", "會話", "開新分支"},
		Taiwan: true,
	}
}

func voiceSettings(q interface {
	QueryRow(string, ...any) *sql.Row
}) (VoiceSettings, error) {
	var value string
	err := q.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingKeyVoice).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultVoiceSettings(), nil
	}
	if err != nil {
		return VoiceSettings{}, err
	}
	// 不先填預設值：清空的語言與情境句沒有寫進 JSON，填了會變回預設。
	var s VoiceSettings
	if json.Unmarshal([]byte(value), &s) != nil {
		return defaultVoiceSettings(), nil // 內容損壞時當成沒設定過，也就是關閉
	}
	return s, nil
}

// VoiceSettings 回傳語音輸入設定；沒存過就是預設值（關閉）。
func (db *DB) VoiceSettings() (VoiceSettings, error) { return voiceSettings(db) }

// UpdateVoiceSettings 在同一筆交易裡讀取、修改並儲存；change 回錯誤時完全不存。
func (db *DB) UpdateVoiceSettings(change func(*VoiceSettings) error) (VoiceSettings, error) {
	tx, err := db.Begin()
	if err != nil {
		return VoiceSettings{}, err
	}
	defer tx.Rollback()
	s, err := voiceSettings(tx)
	if err != nil {
		return VoiceSettings{}, err
	}
	if err := change(&s); err != nil {
		return VoiceSettings{}, err
	}
	value, err := json.Marshal(s)
	if err != nil {
		return VoiceSettings{}, err
	}
	if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingKeyVoice, string(value)); err != nil {
		return VoiceSettings{}, err
	}
	return s, tx.Commit()
}
