package agent

import "strings"

// PermissionModes 回傳該 agent 可用的 permission_mode。
// 值與前端 permModeOptionsFor 對齊，讓繼承時能判斷舊值對新 agent 是否有效。
func PermissionModes(agentType string) []string {
	switch normalizeAgentType(agentType) {
	case TypeAntigravity:
		return []string{"default", "acceptEdits", "plan", "bypassPermissions", "yolo"}
	case TypeKiroACP:
		return []string{"default", "bypassPermissions"}
	case TypeKiro, TypeCodex, TypeTelegram:
		return []string{"default"}
	case TypeCursor:
		return []string{"default", "acceptEdits", "bypassPermissions"}
	default: // claude
		return []string{"default", "acceptEdits", "auto", "bypassPermissions"}
	}
}

// NormalizePermissionMode 若 mode 對該 agent 無效，退回 default。
func NormalizePermissionMode(agentType, mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return "default"
	}
	for _, allowed := range PermissionModes(agentType) {
		if allowed == mode {
			return mode
		}
	}
	return "default"
}
