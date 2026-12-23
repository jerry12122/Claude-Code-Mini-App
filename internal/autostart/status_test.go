package autostart

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "Apps", "claude-miniapp-desktop.exe")
	other := filepath.Join(root, "old", "claude-miniapp-desktop.exe")
	want, err := BuildCommand(exe, "")
	if err != nil {
		t.Fatal(err)
	}
	exists := func(path string) bool {
		return path == exe || path == other
	}

	off := Classify(StatusInput{CurrentExe: exe, ExpectedCommand: want, FileExists: exists})
	if off.State != StateOff || off.Enabled {
		t.Fatalf("關: %+v", off)
	}

	on := Classify(StatusInput{RunValue: want, CurrentExe: exe, ExpectedCommand: want, FileExists: exists})
	if on.State != StateOn || !on.Enabled {
		t.Fatalf("開: %+v", on)
	}

	upperExe := strings.ToUpper(exe)
	upper, err := BuildCommand(upperExe, "")
	if err != nil {
		t.Fatal(err)
	}
	cased := Classify(StatusInput{
		RunValue:        upper,
		CurrentExe:      exe,
		ExpectedCommand: want,
		FileExists:      func(path string) bool { return true },
	})
	if cased.State != StateOn {
		t.Fatalf("大小寫不同應視為同一個檔: %+v", cased)
	}

	missing, err := BuildCommand(filepath.Join(root, "gone", "claude-miniapp-desktop.exe"), "")
	if err != nil {
		t.Fatal(err)
	}
	staleMissing := Classify(StatusInput{RunValue: missing, CurrentExe: exe, ExpectedCommand: want, FileExists: exists})
	if staleMissing.State != StateStale || !staleMissing.Enabled {
		t.Fatalf("檔案不存在應為路徑失效: %+v", staleMissing)
	}

	otherCmd, err := BuildCommand(other, "")
	if err != nil {
		t.Fatal(err)
	}
	staleOther := Classify(StatusInput{RunValue: otherCmd, CurrentExe: exe, ExpectedCommand: want, FileExists: exists})
	if staleOther.State != StateStale || !staleOther.Enabled {
		t.Fatalf("指向別的 exe 應為路徑失效: %+v", staleOther)
	}

	disabled := Classify(StatusInput{
		RunValue:        want,
		CurrentExe:      exe,
		ExpectedCommand: want,
		Approved:        []byte{0x03, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ApprovedPresent: true,
		FileExists:      exists,
	})
	if disabled.State != StateDisabledByWindows || disabled.Enabled {
		t.Fatalf("被 Windows 停用: %+v", disabled)
	}

	enabledApproved := Classify(StatusInput{
		RunValue:        want,
		CurrentExe:      exe,
		ExpectedCommand: want,
		Approved:        []byte{0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
		ApprovedPresent: true,
		FileExists:      exists,
	})
	if enabledApproved.State != StateOn {
		t.Fatalf("StartupApproved 為啟用時應維持開: %+v", enabledApproved)
	}
}
