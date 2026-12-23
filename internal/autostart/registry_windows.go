//go:build windows

package autostart

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

func (s Store) readRun() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.RunKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("讀取開機項目失敗: %w", err)
	}
	defer k.Close()
	val, _, err := k.GetStringValue(s.ValueName)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("讀取開機項目失敗: %w", err)
	}
	return val, nil
}

func (s Store) writeRun(command string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, s.RunKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("寫入開機項目失敗: %w", err)
	}
	defer k.Close()
	if err := k.SetStringValue(s.ValueName, command); err != nil {
		return fmt.Errorf("寫入開機項目失敗: %w", err)
	}
	return nil
}

func (s Store) deleteRun() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.RunKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("刪除開機項目失敗: %w", err)
	}
	defer k.Close()
	if err := k.DeleteValue(s.ValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("刪除開機項目失敗: %w", err)
	}
	return nil
}

func (s Store) readApproved() ([]byte, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.ApprovedKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("讀取 Windows 啟動狀態失敗: %w", err)
	}
	defer k.Close()
	val, _, err := k.GetBinaryValue(s.ValueName)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("讀取 Windows 啟動狀態失敗: %w", err)
	}
	return val, true, nil
}

func (s Store) deleteApproved() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.ApprovedKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("清除 Windows 啟動停用標記失敗: %w", err)
	}
	defer k.Close()
	if err := k.DeleteValue(s.ValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("清除 Windows 啟動停用標記失敗: %w", err)
	}
	return nil
}
