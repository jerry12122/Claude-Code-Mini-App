//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/autostart"
)

func TestApplyLaunchFlagsWorkDir(t *testing.T) {
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	launch, err := applyLaunchFlags([]string{autostart.FlagAutostart, autostart.FlagWorkDir, dir})
	if err != nil {
		t.Fatal(err)
	}
	if !launch.Autostart {
		t.Fatal("應解析到 --autostart")
	}
	got, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got) != filepath.Clean(dir) {
		t.Fatalf("cwd = %q, want %q", got, dir)
	}

	if _, err := applyLaunchFlags([]string{autostart.FlagWorkDir, filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("不存在的工作目錄應失敗")
	}
}

func TestHelperModeDoesNotUseAutostartFlag(t *testing.T) {
	// helper 模式靠環境變數，不靠 --autostart；這裡確認解析器不會把 helper 相關字樣當成開機參數。
	launch, err := autostart.ParseLaunch([]string{"--wails-helper"})
	if err != nil || launch.Autostart {
		t.Fatalf("helper 參數不該被當成開機啟動: %+v %v", launch, err)
	}
}
