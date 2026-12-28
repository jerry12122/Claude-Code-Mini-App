package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const SettingKeyGeneral = "general"

// GeneralSettings 「一般」設定分類。缺欄位即零值，不需遷移。
type GeneralSettings struct {
	// VscodeNoAdmin: 開啟 VSCode 時以一般使用者權限啟動（透過 runas /trustlevel:0x20000），
	// 避免伺服器以系統管理員身分執行本程式時，跳出「Another instance of Code is already
	// running as administrator」錯誤。僅 Windows 有效，其他平台忽略。
	VscodeNoAdmin bool `json:"vscodeNoAdmin"`
	// ClaudeAutoAllowAsk：bypassPermissions 的 Claude run 命中 ask 規則時，由後端直接允許。預設關。
	ClaudeAutoAllowAsk bool `json:"claudeAutoAllowAsk"`
	// AutoResumeOnQuota：5 小時額度用盡後自動繼續。預設關；缺欄位即 false。
	AutoResumeOnQuota bool `json:"autoResumeOnQuota"`
	// QuotaGuardEnabled／QuotaGuardPercent：額度守門。尚未儲存過時由 EffectiveGeneralSettings 依 config 百分比決定。
	QuotaGuardEnabled bool    `json:"quotaGuardEnabled"`
	QuotaGuardPercent float64 `json:"quotaGuardPercent"`
	// QueueDelivery：佇列送出方式。each＝逐筆（預設），batch＝回到閒置並真正取出時一起送。
	QueueDelivery string `json:"queueDelivery"`
	// ReplyOptionsDisabled：關掉「回覆附可點選項」（不再在回合加上選項規則）。預設開，所以存的是關閉旗標；缺欄位即開。
	ReplyOptionsDisabled bool `json:"replyOptionsDisabled"`
	// TelegramPermissionButtons：在 Telegram 通知附上授權內容與按鈕。預設關；內容會經過 Telegram 的伺服器。
	TelegramPermissionButtons bool `json:"telegramPermissionButtons"`
	// TaskGlobalLimit／TaskPerAgentLimit：任務同時執行上限。0 表示畫面還沒存過，有效值改由 config 或預設 3／2 決定。
	TaskGlobalLimit   int `json:"taskGlobalLimit"`
	TaskPerAgentLimit int `json:"taskPerAgentLimit"`
}

const (
	QueueDeliveryEach  = "each"
	QueueDeliveryBatch = "batch"
	// TaskLimitMin／TaskLimitMax 是設定頁允許的同時執行範圍。
	TaskLimitMin = 1
	TaskLimitMax = 20
	// DefaultTaskGlobalLimit／DefaultTaskPerAgentLimit 在畫面與 config 都沒給時使用。
	DefaultTaskGlobalLimit   = 3
	DefaultTaskPerAgentLimit = 2
)

var (
	ErrInvalidQueueDelivery = errors.New("queueDelivery 只能是 each 或 batch")
	ErrInvalidTaskLimit     = errors.New("同時執行數量必須是 1 到 20 的整數")
)

// AutoResumeOnQuota 讀取「額度用盡後自動繼續」開關；沒有設定列時為 false。
func (db *DB) AutoResumeOnQuota() (bool, error) {
	s, err := db.GetGeneralSettings()
	return s.AutoResumeOnQuota, err
}

// GetGeneralSettings 讀取一般設定；無列時回預設值（全 false）。
func (db *DB) GetGeneralSettings() (GeneralSettings, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, SettingKeyGeneral).Scan(&value)
	if err == sql.ErrNoRows {
		s := GeneralSettings{}
		s.normalizeQueueDelivery()
		return s, nil
	}
	if err != nil {
		return GeneralSettings{}, err
	}
	var s GeneralSettings
	if err := json.Unmarshal([]byte(value), &s); err != nil {
		// DB 損壞時回預設，不視為錯誤（與 GetAppearance 一致的容錯策略）。
		return GeneralSettings{QueueDelivery: QueueDeliveryBatch}, nil
	}
	s.normalizeQueueDelivery()
	return s, nil
}

// PutGeneralSettings 整包覆寫一般設定。
// autoResumeOnQuota 由開變關時，在同一筆 BEGIN IMMEDIATE 把每個 session 清成 none、
// 次數歸零、時間清空，並把世代加 1。包含當時已是 none 的普通執行。
// 不刪訊息、不改暫停。寫入失敗則狀態、世代與設定一起回滾。false→false 不推進世代。
func (db *DB) PutGeneralSettings(raw []byte) (GeneralSettings, error) {
	var s GeneralSettings
	if err := json.Unmarshal(raw, &s); err != nil {
		return GeneralSettings{}, err
	}
	delivery, deliverySet, err := queueDeliveryFromRaw(raw)
	if err != nil {
		return GeneralSettings{}, err
	}
	globalLimit, globalSet, err := taskLimitFromRaw(raw, "taskGlobalLimit")
	if err != nil {
		return GeneralSettings{}, err
	}
	perAgentLimit, perAgentSet, err := taskLimitFromRaw(raw, "taskPerAgentLimit")
	if err != nil {
		return GeneralSettings{}, err
	}
	ctx := context.Background()
	tx, err := db.Begin()
	if err != nil {
		return GeneralSettings{}, err
	}
	defer tx.Rollback()
	current, err := readGeneralSettings(ctx, tx)
	if err != nil {
		return GeneralSettings{}, err
	}
	if deliverySet {
		s.QueueDelivery = delivery
	} else {
		s.QueueDelivery = current.QueueDelivery
		s.normalizeQueueDelivery()
	}
	// 舊分頁的固定欄位清單沒有這兩個鍵，缺了就保留原值，避免把上限洗掉。
	if globalSet {
		s.TaskGlobalLimit = globalLimit
	} else {
		s.TaskGlobalLimit = current.TaskGlobalLimit
	}
	if perAgentSet {
		s.TaskPerAgentLimit = perAgentLimit
	} else {
		s.TaskPerAgentLimit = current.TaskPerAgentLimit
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return GeneralSettings{}, err
	}
	if current.AutoResumeOnQuota && !s.AutoResumeOnQuota {
		if _, err := tx.ExecContext(ctx,
			`UPDATE sessions SET
				quota_resume_state = ?,
				quota_resume_attempts = 0,
				quota_resume_at = '',
				quota_resume_generation = quota_resume_generation + 1`,
			QuotaResumeNone); err != nil {
			return GeneralSettings{}, err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		SettingKeyGeneral, string(encoded)); err != nil {
		return GeneralSettings{}, err
	}
	if err := tx.Commit(); err != nil {
		return GeneralSettings{}, err
	}
	return s, nil
}

func readGeneralSettings(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (GeneralSettings, error) {
	var value string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, SettingKeyGeneral).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		s := GeneralSettings{}
		s.normalizeQueueDelivery()
		return s, nil
	}
	if err != nil {
		return GeneralSettings{}, err
	}
	var s GeneralSettings
	if err := json.Unmarshal([]byte(value), &s); err != nil {
		return GeneralSettings{}, nil
	}
	s.normalizeQueueDelivery()
	return s, nil
}

// EffectiveGeneralSettings 回傳一般設定的有效值。任務上限的 config 視為未寫，改用預設 3／2。
func (db *DB) EffectiveGeneralSettings(configGuardPercent float64) (GeneralSettings, error) {
	return db.EffectiveGeneralSettingsWithTasks(configGuardPercent, 0, 0)
}

// EffectiveGeneralSettingsWithTasks 回傳一般設定的有效值。
// 沒有設定列，或 JSON 沒有 quotaGuardPercent 鍵時，守門改由 configGuardPercent 決定：
// 大於 0 則啟用並採用該百分比；否則停用、百分比為 90。其餘欄位仍用已儲存的值（無列則為零值）。
// 任務上限：畫面存過的 1 到 20 → config（>0）→ 預設 3／2。
func (db *DB) EffectiveGeneralSettingsWithTasks(configGuardPercent float64, configTaskGlobal, configTaskPerAgent int) (GeneralSettings, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, SettingKeyGeneral).Scan(&value)
	if err == sql.ErrNoRows {
		s := generalSettingsFromConfig(configGuardPercent)
		s.applyEffectiveTaskLimits(configTaskGlobal, configTaskPerAgent)
		return s, nil
	}
	if err != nil {
		return GeneralSettings{}, err
	}
	var s GeneralSettings
	if err := json.Unmarshal([]byte(value), &s); err != nil {
		out := generalSettingsFromConfig(configGuardPercent)
		out.applyEffectiveTaskLimits(configTaskGlobal, configTaskPerAgent)
		return out, nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(value), &keys); err != nil {
		out := generalSettingsFromConfig(configGuardPercent)
		out.applyEffectiveTaskLimits(configTaskGlobal, configTaskPerAgent)
		return out, nil
	}
	if _, ok := keys["quotaGuardPercent"]; !ok {
		s.QuotaGuardEnabled, s.QuotaGuardPercent = guardFromConfig(configGuardPercent)
	}
	s.normalizeQueueDelivery()
	s.applyEffectiveTaskLimits(configTaskGlobal, configTaskPerAgent)
	return s, nil
}

func (s *GeneralSettings) applyEffectiveTaskLimits(configTaskGlobal, configTaskPerAgent int) {
	s.TaskGlobalLimit = effectiveTaskLimit(s.TaskGlobalLimit, configTaskGlobal, DefaultTaskGlobalLimit)
	s.TaskPerAgentLimit = effectiveTaskLimit(s.TaskPerAgentLimit, configTaskPerAgent, DefaultTaskPerAgentLimit)
}

func effectiveTaskLimit(stored, fromConfig, fallback int) int {
	if stored >= TaskLimitMin && stored <= TaskLimitMax {
		return stored
	}
	if fromConfig > 0 {
		return fromConfig
	}
	return fallback
}

func validTaskLimit(n int) bool {
	return n >= TaskLimitMin && n <= TaskLimitMax
}

// 預設一起送（減少輪數）；只有明確選過逐筆才逐筆。
func (s *GeneralSettings) normalizeQueueDelivery() {
	if s.QueueDelivery != QueueDeliveryEach {
		s.QueueDelivery = QueueDeliveryBatch
	}
}

func queueDeliveryFromRaw(raw []byte) (string, bool, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return "", false, err
	}
	value, ok := keys["queueDelivery"]
	if !ok {
		return "", false, nil
	}
	var delivery string
	if err := json.Unmarshal(value, &delivery); err != nil || (delivery != QueueDeliveryEach && delivery != QueueDeliveryBatch) {
		return "", true, ErrInvalidQueueDelivery
	}
	return delivery, true, nil
}

func taskLimitFromRaw(raw []byte, key string) (int, bool, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return 0, false, err
	}
	value, ok := keys[key]
	if !ok {
		return 0, false, nil
	}
	var n float64
	if err := json.Unmarshal(value, &n); err != nil || n != float64(int(n)) || !validTaskLimit(int(n)) {
		return 0, true, ErrInvalidTaskLimit
	}
	return int(n), true, nil
}

func generalSettingsFromConfig(configGuardPercent float64) GeneralSettings {
	enabled, percent := guardFromConfig(configGuardPercent)
	return GeneralSettings{QuotaGuardEnabled: enabled, QuotaGuardPercent: percent, QueueDelivery: QueueDeliveryBatch}
}

func guardFromConfig(configGuardPercent float64) (enabled bool, percent float64) {
	if configGuardPercent > 0 {
		return true, configGuardPercent
	}
	return false, 90
}
