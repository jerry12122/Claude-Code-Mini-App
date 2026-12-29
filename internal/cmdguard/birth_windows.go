package cmdguard

import (
	"io/fs"
	"syscall"
	"time"
)

// birthTime 是檔案建立時間；mv 進來的檔案會保留原本的時間，所以看得出不是剛做出來的。
func birthTime(fi fs.FileInfo) time.Time {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return time.Time{}
}
