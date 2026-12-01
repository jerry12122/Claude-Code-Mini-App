package config

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func passwordPathIsLink(info os.FileInfo) bool {
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || attributes.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func replacePasswordFile(from, to string) error {
	source, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	// 同目錄、同 volume；不允許 COPY_ALLOWED，也不建立備份。
	return windows.MoveFileEx(source, target, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
