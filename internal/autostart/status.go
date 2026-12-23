package autostart

import (
	"os"
	"path/filepath"
	"strings"
)

// 設定頁用的狀態代碼。
const (
	StateOff               = "off"
	StateOn                = "on"
	StateStale             = "stale"
	StateDisabledByWindows = "disabled_by_windows"
)

// Snapshot 是 GET／PUT 回給前端的狀態。
type Snapshot struct {
	State   string `json:"state"`
	Enabled bool   `json:"enabled"`
	Command string `json:"command,omitempty"`
	Exe     string `json:"exe,omitempty"`
}

// StatusInput 是純函式判斷所需的現況，測試不必碰真的登錄檔。
type StatusInput struct {
	RunValue        string
	CurrentExe      string
	ExpectedCommand string
	Approved        []byte
	ApprovedPresent bool
	FileExists      func(string) bool
}

// Classify 依登錄檔內容判斷關、開、路徑失效、被 Windows 停用。
func Classify(in StatusInput) Snapshot {
	exists := in.FileExists
	if exists == nil {
		exists = fileExists
	}
	raw := strings.TrimSpace(in.RunValue)
	if raw == "" {
		return Snapshot{State: StateOff, Enabled: false}
	}
	parsed, err := ParseCommand(raw)
	exe := ""
	if err == nil {
		exe = parsed.Exe
	}
	snap := Snapshot{Command: raw, Exe: exe}

	if in.ApprovedPresent && startupApprovedDisabled(in.Approved) {
		snap.State = StateDisabledByWindows
		snap.Enabled = false
		return snap
	}

	if err != nil || exe == "" || !exists(exe) || !sameExecutable(exe, in.CurrentExe) || !commandMatches(raw, in.ExpectedCommand) {
		snap.State = StateStale
		snap.Enabled = true
		return snap
	}
	snap.State = StateOn
	snap.Enabled = true
	return snap
}

func commandMatches(got, want string) bool {
	if strings.TrimSpace(want) == "" {
		return true
	}
	g, err1 := ParseCommand(got)
	w, err2 := ParseCommand(want)
	if err1 != nil || err2 != nil {
		return strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(want))
	}
	if !sameExecutable(g.Exe, w.Exe) {
		return false
	}
	if !HasAutostartFlag(mustArgs(got)) || !HasAutostartFlag(mustArgs(want)) {
		return false
	}
	return samePath(g.WorkDir, w.WorkDir) || (g.WorkDir == "" && w.WorkDir == "")
}

func mustArgs(raw string) []string {
	args, err := splitWindowsArgs(raw)
	if err != nil {
		return nil
	}
	return args
}

func sameExecutable(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	na := normalizeExe(a)
	nb := normalizeExe(b)
	if strings.EqualFold(na, nb) {
		return true
	}
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

func normalizeExe(path string) string {
	path = strings.TrimSpace(path)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Clean(path)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// startupApprovedDisabled：Windows 在 StartupApproved\Run 用 12 bytes 記錄。
// 第一個位元組最低位為 1（常見 0x03）表示使用者停用；0x02／0x06 為啟用。
func startupApprovedDisabled(data []byte) bool {
	return len(data) > 0 && data[0]&0x01 == 1
}
