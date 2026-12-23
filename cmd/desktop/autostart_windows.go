//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/autostart"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/server"
)

// desktopAutostart 把登錄檔讀寫接到 HTTP 介面；server 套件因此不必碰 registry。
type desktopAutostart struct{}

func (desktopAutostart) Status() (any, error) {
	return autostart.CurrentStatus()
}

func (desktopAutostart) Set(enabled bool) (any, error) {
	var (
		snap autostart.Snapshot
		err  error
	)
	if enabled {
		snap, err = autostart.EnableCurrent()
	} else {
		snap, err = autostart.DisableCurrent()
	}
	if errors.Is(err, autostart.ErrEphemeralExe) {
		return nil, server.DesktopAutostartRejected(err)
	}
	return snap, err
}

// applyLaunchFlags 在 helper 模式之後解析 --workdir。必須早於 chdirToExeIfConfigured。
func applyLaunchFlags(args []string) (autostart.Launch, error) {
	launch, err := autostart.ParseLaunch(args)
	if err != nil {
		return autostart.Launch{}, err
	}
	if launch.WorkDir == "" {
		return launch, nil
	}
	info, err := os.Stat(launch.WorkDir)
	if err != nil {
		return autostart.Launch{}, fmt.Errorf("無法使用工作目錄 %s: %w", launch.WorkDir, err)
	}
	if !info.IsDir() {
		return autostart.Launch{}, fmt.Errorf("工作目錄不是資料夾: %s", launch.WorkDir)
	}
	if err := os.Chdir(launch.WorkDir); err != nil {
		return autostart.Launch{}, fmt.Errorf("切換工作目錄失敗: %w", err)
	}
	return launch, nil
}
