package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const (
	SettingKeyAppLock         = "app_lock"
	settingKeyAppLockFailures = "app_lock_failures"

	// LockOnHideTelegram：只有 Telegram Mini App 切到背景會鎖（預設）。
	LockOnHideTelegram = "telegram"
	// LockOnHideAll：所有入口切到背景都會鎖。
	LockOnHideAll = "all"
	// LockOnHideNever：切到背景不鎖，只看閒置時間。
	LockOnHideNever = "never"

	DefaultAppLockIdleMinutes = 5
)

// AppLockIdleChoices 是設定頁可選的閒置分鐘數。
var AppLockIdleChoices = []int{1, 5, 15, 30}

var (
	ErrAppLockIdle = errors.New("idleMinutes 只能是 1、5、15 或 30")
	ErrAppLockHide = errors.New("lockOnHide 只能是 telegram、all 或 never")
)

// AppLockSettings 是 App 鎖定設定。解鎖用 web 密碼，這裡不存任何密碼或雜湊。
type AppLockSettings struct {
	Enabled     bool   `json:"enabled"`
	IdleMinutes int    `json:"idleMinutes"`
	LockOnHide  string `json:"lockOnHide"`
}

// IdleDuration 回傳閒置多久後上鎖。
func (s AppLockSettings) IdleDuration() time.Duration {
	return time.Duration(s.IdleMinutes) * time.Minute
}

func (s *AppLockSettings) normalize() {
	if !validIdle(s.IdleMinutes) {
		s.IdleMinutes = DefaultAppLockIdleMinutes
	}
	if !validHide(s.LockOnHide) {
		s.LockOnHide = LockOnHideTelegram
	}
}

// Validate 檢查使用者送來的設定值；不合法時不寫入。
func (s AppLockSettings) Validate() error {
	if !validIdle(s.IdleMinutes) {
		return ErrAppLockIdle
	}
	if !validHide(s.LockOnHide) {
		return ErrAppLockHide
	}
	return nil
}

func validIdle(n int) bool {
	for _, c := range AppLockIdleChoices {
		if n == c {
			return true
		}
	}
	return false
}

func validHide(v string) bool {
	return v == LockOnHideTelegram || v == LockOnHideAll || v == LockOnHideNever
}

// GetAppLockSettings 讀取 App 鎖定設定；沒有設定列時回預設（關閉、5 分鐘、只鎖 Telegram 背景）。
func (db *DB) GetAppLockSettings() (AppLockSettings, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, SettingKeyAppLock).Scan(&value)
	var s AppLockSettings
	if errors.Is(err, sql.ErrNoRows) {
		s.normalize()
		return s, nil
	}
	if err != nil {
		return AppLockSettings{}, err
	}
	if json.Unmarshal([]byte(value), &s) != nil {
		// 設定損壞時寧可保持上鎖：只信任 enabled 為 true 的情況，其餘回預設。
		s = AppLockSettings{Enabled: true}
	}
	s.normalize()
	return s, nil
}

// PutAppLockSettings 整包覆寫 App 鎖定設定。
func (db *DB) PutAppLockSettings(s AppLockSettings) (AppLockSettings, error) {
	if err := s.Validate(); err != nil {
		return AppLockSettings{}, err
	}
	encoded, err := json.Marshal(s)
	if err != nil {
		return AppLockSettings{}, err
	}
	if _, err := db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		SettingKeyAppLock, string(encoded)); err != nil {
		return AppLockSettings{}, err
	}
	return s, nil
}

// AppLockFailures 是解鎖密碼連續錯誤的狀態；存 DB，重啟不歸零。
type AppLockFailures struct {
	Count        int       `json:"count"`
	BlockedUntil time.Time `json:"blockedUntil"`
}

// GetAppLockFailures 讀取解鎖錯誤狀態；沒有資料時為零值。
func (db *DB) GetAppLockFailures() (AppLockFailures, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingKeyAppLockFailures).Scan(&value)
	var f AppLockFailures
	if errors.Is(err, sql.ErrNoRows) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	_ = json.Unmarshal([]byte(value), &f)
	return f, nil
}

// PutAppLockFailures 覆寫解鎖錯誤狀態。
func (db *DB) PutAppLockFailures(f AppLockFailures) error {
	encoded, err := json.Marshal(f)
	if err != nil {
		return err
	}
	_, err = db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		settingKeyAppLockFailures, string(encoded))
	return err
}
