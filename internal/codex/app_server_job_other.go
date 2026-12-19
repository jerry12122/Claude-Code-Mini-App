//go:build !windows && !linux

package codex

import (
	"errors"
	"os"
)

func startAppServerProcess(_, _ string, _ []string, _, _ *os.File) (appServerProcess, error) {
	return appServerProcess{}, errors.New("此平台目前無法驗證 Codex Plan 的程序樹收束")
}
