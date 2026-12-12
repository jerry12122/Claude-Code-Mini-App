//go:build windows

package vault

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	crypt32       = windows.NewLazySystemDLL("crypt32.dll")
	protectMemory = crypt32.NewProc("CryptProtectMemory")
	unprotectMem  = crypt32.NewProc("CryptUnprotectMemory")
)

const cryptProtectMemorySameProcess = 0

func cryptCall(p *windows.LazyProc, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	r, _, err := p.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), cryptProtectMemorySameProcess)
	if r == 0 {
		return fmt.Errorf("%s: %w", p.Name, err)
	}
	return nil
}

func platformGuard() guard {
	return guard{
		lock: func(b []byte) error {
			if len(b) == 0 {
				return nil
			}
			return windows.VirtualLock(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		},
		seal: func(b []byte) error { return cryptCall(protectMemory, b) },
		open: func(b []byte) error { return cryptCall(unprotectMem, b) },
		unlock: func(b []byte) {
			if len(b) > 0 {
				_ = windows.VirtualUnlock(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
			}
		},
	}
}
