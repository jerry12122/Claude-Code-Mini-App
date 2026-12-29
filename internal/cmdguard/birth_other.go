//go:build !windows

package cmdguard

import (
	"io/fs"
	"time"
)

// ponytail: 標準庫在其他系統拿不到建立時間，一律當成很久以前就有，改由審查判斷；要支援再用 statx。
func birthTime(fs.FileInfo) time.Time { return time.Time{} }
