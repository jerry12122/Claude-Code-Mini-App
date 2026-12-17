package shell

import (
	"path/filepath"
	"strings"
)

// tokenMatchesAllowlist 判斷第一個指令名稱（正規化後）是否在清單內。
// 清單只決定「能否免確認直接執行」，不在清單內的指令仍可經擁有者確認後執行（見 ClassifyShellLine）。
func tokenMatchesAllowlist(line string, allowlist []string) bool {
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return false
	}
	cmd := normalizeCommandToken(parts[0])
	if cmd == "" {
		return false
	}
	for _, a := range allowlist {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if cmd == normalizeCommandToken(a) {
			return true
		}
	}
	return false
}

func normalizeCommandToken(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	t = filepath.Base(t)
	t = strings.ToLower(t)
	t = strings.TrimSuffix(t, ".exe")
	t = strings.TrimSuffix(t, ".cmd")
	t = strings.TrimSuffix(t, ".bat")
	t = strings.TrimSuffix(t, ".com")
	return t
}

func containsShellChainingOrSubstitution(line string) bool {
	if strings.Contains(line, "&&") || strings.Contains(line, "||") {
		return true
	}
	if strings.Contains(line, "\n") || strings.Contains(line, "\r") {
		return true
	}
	if strings.Contains(line, "|") {
		return true
	}
	if strings.Contains(line, ";") {
		return true
	}
	if strings.Contains(line, "`") {
		return true
	}
	if strings.Contains(line, "$(") {
		return true
	}
	return false
}
