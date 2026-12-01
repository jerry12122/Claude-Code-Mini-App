package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
)

// 遷移鎖只協調 Mini-App 的遷移者。外部變動在提交前重查並拒絕；不寫明文備份。
func migratePasswordFile(path string, before, after []byte, replace func(string, string) error) error {
	fail := errors.New("密碼設定遷移失敗；原設定未採用，請檢查檔案權限或並行修改")
	path, err := filepath.Abs(path)
	if err != nil {
		return fail
	}
	for part := path; ; part = filepath.Dir(part) {
		st, err := os.Lstat(part)
		if err != nil || passwordPathIsLink(st) {
			return fail
		}
		if parent := filepath.Dir(part); parent == part {
			break
		}
	}
	lockPath := path + ".password-migration.lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fail
	}
	lockInfo, err := lock.Stat()
	_ = lock.Close()
	if err != nil {
		return fail
	}
	defer func() {
		if st, err := os.Lstat(lockPath); err == nil && os.SameFile(lockInfo, st) {
			_ = os.Remove(lockPath)
		}
	}()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fail
	}
	unchanged := func() bool {
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || !os.SameFile(info, st) {
			return false
		}
		data, err := os.ReadFile(path)
		return err == nil && bytes.Equal(data, before)
	}
	if !unchanged() {
		return fail
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".password-hash-*")
	if err != nil {
		return fail
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(after); err != nil {
		_ = tmp.Close()
		return fail
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fail
	}
	if err := tmp.Close(); err != nil {
		return fail
	}
	if !unchanged() {
		return fail
	}
	if err := replace(name, path); err != nil {
		return fail
	}
	return nil
}
