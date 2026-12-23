package antigravity

import (
	"os"
	"strings"
	"time"
)

// 以下兩項是 #81 的暫定預設，尚未定案。之後要改數值或開關時只動這裡。
const (
	// ProvisionalACPPermissionWait：default 模式下等使用者批准的上限。
	// 逾時選 reject_once（沒有則 reject_always），這一輪繼續，不回 cancelled。
	ProvisionalACPPermissionWait = 30 * time.Minute

	// ProvisionalLegacyStreamJSONKeep：舊 stream-json 路徑暫定再留兩個版本後刪。
	ProvisionalLegacyStreamJSONKeep = 2

	// EnvLegacyStreamJSON=1 時恢復舊選路：沒有專屬指令走 stream-json／print 後備。
	EnvLegacyStreamJSON = "CC_AGY_LEGACY_STREAM_JSON"
)

// 測試可改短；正式路徑讀上面的暫定常數。
var (
	acpPermissionWait = ProvisionalACPPermissionWait
	acpPromptTimeout  = 30 * time.Minute
)

func permissionWait() time.Duration { return acpPermissionWait }

func promptTimeout() time.Duration { return acpPromptTimeout }

func legacyStreamJSON() bool {
	return strings.TrimSpace(os.Getenv(EnvLegacyStreamJSON)) == "1"
}

func forcePrintText() bool {
	return os.Getenv("CC_AGY_FORCE_PRINT_TEXT") == "1"
}

func compactPrompt(prompt string) bool {
	return strings.TrimSpace(prompt) == "/compact"
}
