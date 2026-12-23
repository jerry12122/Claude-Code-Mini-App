package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Store 讀寫開機項目。測試可改 Key／ValueName，避免碰到真的 Run。
type Store struct {
	RunKey      string
	ApprovedKey string
	ValueName   string
}

// DefaultStore 是正式環境用的 HKCU Run 項目。
func DefaultStore() Store {
	return Store{
		RunKey:      DefaultRunKey,
		ApprovedKey: DefaultApprovedKey,
		ValueName:   DefaultValueName,
	}
}

func (s Store) withDefaults() Store {
	if s.RunKey == "" {
		s.RunKey = DefaultRunKey
	}
	if s.ApprovedKey == "" {
		s.ApprovedKey = DefaultApprovedKey
	}
	if s.ValueName == "" {
		s.ValueName = DefaultValueName
	}
	return s
}

// CurrentStatus 讀目前行程對應的開機狀態。
func CurrentStatus() (Snapshot, error) {
	return DefaultStore().Status()
}

// EnableCurrent 把開機項目改寫成目前這個執行檔。
func EnableCurrent() (Snapshot, error) {
	return DefaultStore().Set(true)
}

// DisableCurrent 刪除開機項目。
func DisableCurrent() (Snapshot, error) {
	return DefaultStore().Set(false)
}

// Status 讀登錄檔並分類。
func (s Store) Status() (Snapshot, error) {
	s = s.withDefaults()
	exe, expected, err := currentExpected()
	if err != nil {
		return Snapshot{}, err
	}
	raw, err := s.readRun()
	if err != nil {
		return Snapshot{}, err
	}
	approved, present, err := s.readApproved()
	if err != nil {
		return Snapshot{}, err
	}
	return Classify(StatusInput{
		RunValue:        raw,
		CurrentExe:      exe,
		ExpectedCommand: expected,
		Approved:        approved,
		ApprovedPresent: present,
	}), nil
}

// Set 打開或關閉開機啟動。打開時若被 Windows 停用，會清掉 StartupApproved 同名值。
func (s Store) Set(enabled bool) (Snapshot, error) {
	s = s.withDefaults()
	if !enabled {
		if err := s.deleteRun(); err != nil {
			return Snapshot{}, err
		}
		if err := s.deleteApproved(); err != nil {
			return Snapshot{}, err
		}
		return s.Status()
	}
	exe, expected, err := currentExpected()
	if err != nil {
		return Snapshot{}, err
	}
	if IsEphemeralExe(exe, os.TempDir()) {
		return Snapshot{}, ErrEphemeralExe
	}
	if err := s.writeRun(expected); err != nil {
		return Snapshot{}, err
	}
	// 使用者在設定頁明確再打開：清掉 Windows 的停用標記，平常讀取不動它。
	if err := s.deleteApproved(); err != nil {
		return Snapshot{}, err
	}
	return s.Status()
}

func currentExpected() (exe, command string, err error) {
	exe, err = os.Executable()
	if err != nil {
		return "", "", fmt.Errorf("無法取得執行檔路徑: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return "", "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	installed := fileExists(filepath.Join(filepath.Dir(exe), "installed.flag"))
	workDir := PortableWorkDir(installed, filepath.Dir(exe), cwd)
	command, err = BuildCommand(exe, workDir)
	return exe, command, err
}

// ErrUnsupported 表示目前作業系統沒有這項功能。
var ErrUnsupported = errors.New("開機自動啟動只支援 Windows 桌面版")
