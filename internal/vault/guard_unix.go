//go:build unix

package vault

import "golang.org/x/sys/unix"

func platformGuard() guard {
	return guard{
		lock:   func(b []byte) error { return unix.Mlock(b) },
		seal:   func([]byte) error { return nil },
		open:   func([]byte) error { return nil },
		unlock: func(b []byte) { _ = unix.Munlock(b) },
	}
}
