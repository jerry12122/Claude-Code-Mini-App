//go:build !windows

package sysenv

const supported = false

func readSystem() (map[string]string, error) { return nil, ErrUnsupported }
