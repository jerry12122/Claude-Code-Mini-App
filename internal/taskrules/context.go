package taskrules

import (
	"strings"
	"unicode/utf8"
)

const (
	// MaxParentConclusionRunes 是父任務結論的字數上限；超過時保留結尾，並在開頭加省略標記。
	MaxParentConclusionRunes = 2000
	// truncatedConclusionMark 算進 MaxParentConclusionRunes，讓 agent 看得出前文被切掉。
	truncatedConclusionMark = "…"
	// MaxAgreementsRunes 是共同約定的字數上限；超過時保留開頭。
	MaxAgreementsRunes = 2000
)

// ContextPack 是組成脈絡包文字的材料。空欄位的段落會省略。
type ContextPack struct {
	Goal             string
	UserWords        string
	ParentConclusion string
	Agreements       string
	WorkDir          string
	Branch           string
}

// BuildContext 把目標、使用者原話、父任務結論、共同約定、資料夾與分支組成一段文字。
// 字數以 rune 計算，截斷時不會切壞中文。
func BuildContext(p ContextPack) string {
	var b strings.Builder
	writeSection(&b, "目標", strings.TrimSpace(p.Goal))
	writeSection(&b, "使用者原話", strings.TrimSpace(p.UserWords))
	writeSection(&b, "父任務結論", clipRunes(strings.TrimSpace(p.ParentConclusion), MaxParentConclusionRunes, true))
	writeSection(&b, "共同約定", clipRunes(strings.TrimSpace(p.Agreements), MaxAgreementsRunes, false))
	writeSection(&b, "資料夾", strings.TrimSpace(p.WorkDir))
	writeSection(&b, "分支", strings.TrimSpace(p.Branch))
	return strings.TrimSpace(b.String())
}

// RuneCount 回傳字數，供 /tasks/:id/context 的 chars 使用。
func RuneCount(s string) int {
	return utf8.RuneCountInString(s)
}

func writeSection(b *strings.Builder, title, body string) {
	if body == "" {
		return
	}
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString(title)
	b.WriteString("：\n")
	b.WriteString(body)
}

// clipRunes 依 rune 截斷。keepEnd 為真時保留結尾，給父任務結論用。
func clipRunes(s string, max int, keepEnd bool) string {
	if max <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if keepEnd {
		mark := []rune(truncatedConclusionMark)
		keep := max - len(mark)
		if keep < 0 {
			keep = 0
		}
		if keep > len(runes) {
			keep = len(runes)
		}
		return truncatedConclusionMark + string(runes[len(runes)-keep:])
	}
	return string(runes[:max])
}
