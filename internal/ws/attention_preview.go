package ws

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

const attentionPreviewRunes = 120

// AttentionPreview 是「等你處理」每一項的內容：在等你什麼，或剛回了什麼。沒有可寫的就回空字串，畫面改顯示名稱。
func AttentionPreview(database *db.DB, s *db.Session) string {
	if s == nil || s.AgentType == agent.TypeTelegram {
		return ""
	}
	switch s.Status {
	case db.SessionStatusAwaitingConfirm:
		raw := []byte(s.PendingDenials)
		if tools, ok := permPending(s.ID); ok {
			raw, _ = json.Marshal(tools)
		}
		return permissionPreview(raw)
	case db.SessionStatusAwaitingInput:
		if q := questionPending(s.ID); q != nil && len(q.Questions) > 0 {
			return plainPreview(q.Questions[0].Question)
		}
		return ""
	case db.SessionStatusAwaitingShellConfirm:
		var p shellPendingPayload
		if json.Unmarshal([]byte(s.ShellPending), &p) != nil || strings.TrimSpace(p.Line) == "" {
			return ""
		}
		return oneLine("想執行：" + visibleText(p.Line))
	}
	if s.UnreadCount == 0 && !s.ManualUnread {
		return ""
	}
	if s.LastErrorText != "" {
		return oneLine("出錯了：" + s.LastErrorText)
	}
	text, err := database.LatestAssistantText(s.ID)
	if err != nil {
		return ""
	}
	return plainPreview(text)
}

// permissionPreview 不採用 agent 自己在 tool_input 寫的 description：那段可以跟實際指令不符。
func permissionPreview(raw []byte) string {
	var asks []agent.PermissionDenial
	if json.Unmarshal(raw, &asks) != nil || len(asks) == 0 {
		return ""
	}
	d := asks[0]
	target := visibleText(denialTarget(d))
	var text string
	switch {
	case d.Review != nil && strings.TrimSpace(d.Review.Summary) != "":
		text = visibleText(d.Review.Summary)
	case d.ToolName == "Bash" || d.ToolName == "PowerShell":
		text = "想執行：" + target
	case d.ToolName == "Read":
		text = "想讀取 " + filepath.Base(target)
	case d.ToolName == "Write" || d.ToolName == "Edit" || d.ToolName == "MultiEdit" || d.ToolName == "NotebookEdit":
		text = "想修改 " + filepath.Base(target)
	case d.ToolName == "WebFetch":
		text = "想開網頁：" + target
	default:
		text = "想使用 " + visibleText(d.ToolName)
	}
	if len(asks) > 1 {
		return fmt.Sprintf("%s（共 %d 項）", oneLine(text), len(asks))
	}
	return oneLine(text)
}

var (
	mdImage  = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	mdLink   = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdBullet = regexp.MustCompile(`^(?:>\s*)*(?:[-*+]\s+)?(?:\[[ xX]\]\s+)?`)
	mdRule   = regexp.MustCompile(`^[-*_\s]{3,}$`)
	mdMarks  = strings.NewReplacer("**", "", "`", "", "~~", "")
)

// plainPreview 把回覆的 Markdown 壓成一小段純文字；標題、表格與程式碼區塊不算內容，除非只有標題。
func plainPreview(md string) string {
	var body, heads []string
	fenced := false
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced || line == "" || strings.HasPrefix(line, "|") || mdRule.MatchString(line) {
			continue
		}
		text := strings.TrimSpace(mdMarks.Replace(mdLink.ReplaceAllString(mdImage.ReplaceAllString(mdBullet.ReplaceAllString(line, ""), ""), "$1")))
		if head := strings.TrimLeft(text, "#"); head != text && strings.HasPrefix(head, " ") {
			heads = append(heads, strings.TrimSpace(head))
		} else if text != "" {
			body = append(body, text)
		}
	}
	if len(body) == 0 {
		body = heads
	}
	return oneLine(strings.Join(body, " "))
}

func oneLine(s string) string {
	return truncateRunes(strings.Join(strings.Fields(s), " "), attentionPreviewRunes)
}

// TaskAttentionPreview 給主題列表用：等使用者時寫在等什麼，已回報時寫結論開頭；其他狀態不填。
func TaskAttentionPreview(database *db.DB, s *db.Session, state, result string) string {
	switch state {
	case taskrules.StateNeedsYou:
		return AttentionPreview(database, s)
	case taskrules.StateResult:
		return plainPreview(result)
	}
	return ""
}
