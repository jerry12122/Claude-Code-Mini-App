package antigravity

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// agy 不在事件裡帶圖片內容：看圖時只給檔案路徑，MCP 工具回傳的圖會先存進它自己的對話資料夾，
// 再以這行文字指出位置。
var acpOffloaded = regexp.MustCompile(`\[Resource offloaded to (file:///[^\]\r\n]+)\]`)

// showImages 把工具看過或回傳的圖片接進回覆。呼叫端須持有 s.mu。
func (s *acpRunState) showImages(kind string, tool *agent.ToolCall) {
	var text string
	if kind == "read" {
		var input struct{ Path string }
		if json.Unmarshal(tool.Arguments, &input) == nil {
			text = s.images.File(input.Path)
		}
	} else {
		for _, m := range acpOffloaded.FindAllStringSubmatch(tool.Output, -1) {
			if path := acpOffloadedPath(m[1], s.sessionID); path != "" {
				text += s.images.File(path)
			}
		}
	}
	if text == "" {
		return
	}
	if !s.started {
		s.started = true
		s.cb(agent.Event{Type: agent.EventStreamStart})
	}
	s.cb(agent.Event{Type: agent.EventDelta, Text: text})
}

// acpOffloadedPath 只接受這個對話自己的資料夾。那行文字來自工具輸出，外部工具可以仿造，
// 不能讓它指到別的檔案。
func acpOffloadedPath(raw, sessionID string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "" || sessionID == "" {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/")
	}
	p = filepath.Clean(filepath.FromSlash(p))
	if !strings.Contains(filepath.ToSlash(p), "/brain/"+sessionID+"/") {
		return ""
	}
	return p
}
