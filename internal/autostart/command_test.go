package autostart

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildAndParseCommand(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name    string
		exe     string
		workDir string
	}{
		{"空白路徑", filepath.Join(root, "Program Files", "Claude MiniApp", "claude-miniapp-desktop.exe"), ""},
		{"中文路徑", filepath.Join(root, "便攜版", "桌面", "claude-miniapp-desktop.exe"), ""},
		{"便攜版工作目錄", filepath.Join(root, "portable", "claude-miniapp-desktop.exe"), filepath.Join(root, "設定 資料")},
		{"安裝版沒有工作目錄", filepath.Join(root, "Programs", "ClaudeMiniApp", "claude-miniapp-desktop.exe"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := BuildCommand(tc.exe, tc.workDir)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(raw, FlagAutostart) {
				t.Fatalf("命令列缺少 %s: %s", FlagAutostart, raw)
			}
			if !strings.HasPrefix(raw, `"`) {
				t.Fatalf("執行檔應加引號: %s", raw)
			}
			got, err := ParseCommand(raw)
			if err != nil {
				t.Fatal(err)
			}
			if got.Exe != tc.exe {
				t.Fatalf("exe = %q, want %q (raw %s)", got.Exe, tc.exe, raw)
			}
			if got.WorkDir != tc.workDir {
				t.Fatalf("workdir = %q, want %q (raw %s)", got.WorkDir, tc.workDir, raw)
			}
			if tc.workDir == "" && strings.Contains(raw, FlagWorkDir) {
				t.Fatalf("安裝版不該帶工作目錄: %s", raw)
			}
			if tc.workDir != "" && !strings.Contains(raw, FlagWorkDir) {
				t.Fatalf("便攜版應帶工作目錄: %s", raw)
			}
		})
	}
}

func TestParseLaunch(t *testing.T) {
	work := t.TempDir()
	launch, err := ParseLaunch([]string{FlagAutostart, FlagWorkDir, work})
	if err != nil {
		t.Fatal(err)
	}
	if !launch.Autostart || launch.WorkDir != work {
		t.Fatalf("%+v", launch)
	}
	plain, err := ParseLaunch(nil)
	if err != nil || plain.Autostart || plain.WorkDir != "" {
		t.Fatalf("不帶參數應維持原行為: %+v %v", plain, err)
	}
	if _, err := ParseLaunch([]string{FlagWorkDir}); err == nil {
		t.Fatal("缺少工作目錄應失敗")
	}
}

func TestHideAndSecondInstance(t *testing.T) {
	if !ShouldHideWindow(true, false) {
		t.Fatal("開機啟動且非設定模式應隱藏視窗")
	}
	if ShouldHideWindow(true, true) {
		t.Fatal("設定模式應忽略 --autostart 並顯示視窗")
	}
	if ShouldHideWindow(false, false) {
		t.Fatal("不帶參數應顯示視窗")
	}
	if ShouldShowOnSecondInstance([]string{"claude-miniapp-desktop.exe", FlagAutostart}) {
		t.Fatal("第二份帶 --autostart 不該叫出視窗")
	}
	if !ShouldShowOnSecondInstance([]string{"claude-miniapp-desktop.exe"}) {
		t.Fatal("不帶參數的第二次啟動應叫出視窗")
	}
	if !IsSetupEntry("http://127.0.0.1:8080/?setup=abc") {
		t.Fatal("設定網址應被認出")
	}
	if IsSetupEntry("http://127.0.0.1:8080") {
		t.Fatal("正常網址不是設定模式")
	}
}

func TestEphemeralAndPortableWorkDir(t *testing.T) {
	temp := t.TempDir()
	if !IsEphemeralExe(filepath.Join(temp, "go-build123", "exe", "desktop.exe"), temp) {
		t.Fatal("go-build 暫存檔應拒絕")
	}
	app := filepath.Join(t.TempDir(), "claude-miniapp-desktop.exe")
	if IsEphemeralExe(app, temp) {
		t.Fatal("正式 exe 不該當成暫存檔")
	}
	exeDir := filepath.Join(t.TempDir(), "app")
	other := filepath.Join(t.TempDir(), "shortcut")
	if got := PortableWorkDir(true, exeDir, other); got != "" {
		t.Fatalf("安裝版不該寫工作目錄，得到 %q", got)
	}
	if got := PortableWorkDir(false, exeDir, exeDir); got != "" {
		t.Fatalf("工作目錄就是 exe 目錄時不該多寫參數，得到 %q", got)
	}
	if got := PortableWorkDir(false, exeDir, other); got != other {
		t.Fatalf("便攜版應保留捷徑工作目錄，得到 %q", got)
	}
}
