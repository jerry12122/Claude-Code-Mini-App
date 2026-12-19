package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// SettingKeyRuntimePrefs 存設定頁上可以改、原本只在 config.yaml 的值：通知、預設通知對象、登入有效期、Debug 日誌。
// 每個欄位 nil 表示設定頁沒改過，沿用 config.yaml（或程式預設）。
const SettingKeyRuntimePrefs = "runtime_prefs"

// 允許的範圍；設定頁用下拉選單，這裡擋掉手動送來的離譜值。
const (
	NotifyErrorPreviewMin  = 100
	NotifyErrorPreviewMax  = 4000
	NotifyPromptPreviewMin = 40
	NotifyPromptPreviewMax = 1000
	SessionTTLHoursMin     = 1
	SessionTTLHoursMax     = 24 * 365
)

// NotifyPrefs 對應 config.yaml 的 notify 區塊。
type NotifyPrefs struct {
	OnError          bool `json:"onError"`
	OnCancel         bool `json:"onCancel"`
	OnShellError     bool `json:"onShellError"`
	ErrorPreviewLen  int  `json:"errorPreviewLen"`
	IncludePrompt    bool `json:"includePrompt"`
	PromptPreviewLen int  `json:"promptPreviewLen"`
}

// RuntimePrefs 是設定頁存的覆寫值。
type RuntimePrefs struct {
	Notify            *NotifyPrefs `json:"notify,omitempty"`
	DefaultNotifyTgID *int64       `json:"defaultNotifyTgId,omitempty"`
	SessionTTLHours   *int         `json:"sessionTtlHours,omitempty"`
	DebugLog          *bool        `json:"debugLog,omitempty"`
}

// Validate 檢查有填的欄位。
func (p RuntimePrefs) Validate() error {
	if n := p.Notify; n != nil {
		if n.ErrorPreviewLen < NotifyErrorPreviewMin || n.ErrorPreviewLen > NotifyErrorPreviewMax {
			return fmt.Errorf("錯誤內容長度須介於 %d 到 %d 字", NotifyErrorPreviewMin, NotifyErrorPreviewMax)
		}
		if n.PromptPreviewLen < NotifyPromptPreviewMin || n.PromptPreviewLen > NotifyPromptPreviewMax {
			return fmt.Errorf("提示長度須介於 %d 到 %d 字", NotifyPromptPreviewMin, NotifyPromptPreviewMax)
		}
	}
	if p.DefaultNotifyTgID != nil && *p.DefaultNotifyTgID < 0 {
		return errors.New("通知對象不正確")
	}
	if h := p.SessionTTLHours; h != nil && (*h < SessionTTLHoursMin || *h > SessionTTLHoursMax) {
		return fmt.Errorf("登入有效期須介於 %d 到 %d 小時", SessionTTLHoursMin, SessionTTLHoursMax)
	}
	return nil
}

// GetRuntimePrefs 讀取覆寫值；沒有設定列或內容損壞時回空（全部沿用 config）。
func (db *DB) GetRuntimePrefs() (RuntimePrefs, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, SettingKeyRuntimePrefs).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return RuntimePrefs{}, nil
	}
	if err != nil {
		return RuntimePrefs{}, err
	}
	var p RuntimePrefs
	if json.Unmarshal([]byte(value), &p) != nil || p.Validate() != nil {
		return RuntimePrefs{}, nil
	}
	return p, nil
}

// PutRuntimePrefs 整包覆寫。
func (db *DB) PutRuntimePrefs(p RuntimePrefs) error {
	if err := p.Validate(); err != nil {
		return err
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, SettingKeyRuntimePrefs, string(encoded))
	return err
}
