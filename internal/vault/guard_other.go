//go:build !windows && !unix

package vault

func platformGuard() guard {
	nop := func([]byte) error { return nil }
	return guard{lock: nop, seal: nop, open: nop, unlock: func([]byte) {}}
}
