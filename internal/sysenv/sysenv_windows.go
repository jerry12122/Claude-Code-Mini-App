//go:build windows

package sysenv

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const supported = true

const systemEnvKey = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`

// readSystem 讀 HKLM 與 HKCU 的 Environment：使用者的值蓋過系統的，PATH 則是系統接使用者。
func readSystem() (map[string]string, error) {
	system, err := readKey(registry.LOCAL_MACHINE, systemEnvKey)
	if err != nil {
		return nil, err
	}
	user, err := readKey(registry.CURRENT_USER, "Environment")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return nil, err
	}
	out := make(map[string]string, len(system)+len(user))
	for k, v := range system {
		out[k] = v
	}
	for k, v := range user {
		out[k] = v
	}
	var sysPath, userPath string
	for k, v := range system {
		if strings.EqualFold(k, "Path") {
			sysPath = v
			delete(out, k)
		}
	}
	for k, v := range user {
		if strings.EqualFold(k, "Path") {
			userPath = v
			delete(out, k)
		}
	}
	if p := mergePath(sysPath, userPath); p != "" {
		out["PATH"] = p
	}
	return out, nil
}

func readKey(root registry.Key, path string) (map[string]string, error) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(names))
	for _, name := range names {
		v, typ, err := k.GetStringValue(name)
		if err != nil {
			continue // 不是字串的值（REG_DWORD 等）略過
		}
		if typ == registry.EXPAND_SZ {
			if expanded, err := registry.ExpandString(v); err == nil {
				v = expanded
			}
		}
		out[name] = v
	}
	return out, nil
}
