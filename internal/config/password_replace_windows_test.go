package config

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPasswordNativeWriteFailureFailsClosed(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	path := filepath.Join(dir, "config.yaml")
	before := []byte("no_auth: true\nweb:\n  password: synthetic-secret\n")
	if os.WriteFile(path, before, 0600) != nil {
		t.Fatal("fixture")
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal("fixture native handle")
	}
	defer windows.CloseHandle(h)
	cfg, err := Load()
	if err == nil || cfg != nil || bytes.Contains([]byte(err.Error()), []byte("synthetic-secret")) {
		t.Fatal("migration write failure did not fail closed")
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, before) {
		t.Fatal("failed native replacement damaged original config")
	}
	assertNoTemp(t, dir, path)
}

func TestPasswordMigrationRejectsWindowsJunction(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "linked")
	if os.Mkdir(target, 0700) != nil {
		t.Fatal("fixture directory")
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	cmd := exec.Command(`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile", "-NonInteractive", "-Command", "New-Item -ItemType Junction -Path "+quote(link)+" -Target "+quote(target)+" -ErrorAction Stop | Out-Null")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		t.Fatal("native junction fixture setup failed")
	}
	defer os.Remove(link)
	path := filepath.Join(link, "config.yaml")
	before := []byte("synthetic original")
	if os.WriteFile(path, before, 0600) != nil {
		t.Fatal("fixture file")
	}
	if migratePasswordFile(path, before, []byte("hash only"), replacePasswordFile) == nil {
		t.Fatal("junction migration accepted")
	}
	after, _ := os.ReadFile(filepath.Join(target, "config.yaml"))
	if !bytes.Equal(after, before) {
		t.Fatal("junction target was modified")
	}
}
