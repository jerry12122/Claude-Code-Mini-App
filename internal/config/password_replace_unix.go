//go:build !windows

package config

import "os"

func passwordPathIsLink(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

func replacePasswordFile(from, to string) error { return os.Rename(from, to) }
