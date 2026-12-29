package antigravity

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// 事件格式取自真實的 agy acp 輸出。
func TestACPShowsImages(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	file := func(content string, parts ...string) string {
		p := filepath.Join(append([]string{dir}, parts...)...)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	offload := func(p string) string {
		return "done\n[Resource offloaded to " + (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(p), "/")}).String() + "]"
	}
	png := "\x89PNG\r\n\x1a\n"
	shot := file(png+"shot", "shot.png")
	mine := file(png+"mcp", "my home", "brain", "sess-1", ".system_generated", "steps", "4", "media_0.png")
	other := file(png+"other", "my home", "brain", "sess-2", "media_0.png")

	var text string
	s := &acpRunState{active: true, sessionID: "sess-1", tools: map[string]*agent.ToolCall{}, completed: map[string]bool{},
		cb: func(e agent.Event) {
			if e.Type == agent.EventDelta {
				text += e.Text
			}
		}}
	n := 0
	run := func(kind, status, path, output string) int {
		n++
		text = ""
		id := string(rune('a' + n))
		for _, u := range []map[string]any{
			{"sessionUpdate": "tool_call", "toolCallId": id, "kind": kind, "status": "in_progress", "rawInput": map[string]any{"Path": path}},
			{"sessionUpdate": "tool_call_update", "toolCallId": id, "kind": kind, "status": status, "rawInput": map[string]any{"Path": path}, "rawOutput": output,
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": output}}}},
		} {
			raw, _ := json.Marshal(map[string]any{"sessionId": "sess-1", "update": u})
			if err := s.update(acpMessage{Method: "session/update", Params: raw}); err != nil {
				t.Fatal(err)
			}
		}
		return strings.Count(text, "![screenshot](/uploads/")
	}
	for _, tc := range []struct {
		name, kind, status, path, output string
		want                             int
	}{
		{"讀取失敗", "read", "failed", shot, "", 0},
		{"看圖", "read", "completed", shot, "Showing binary file of type image/png", 1},
		{"再看一次同一張", "read", "completed", shot, "", 0},
		{"讀文字檔", "read", "completed", file("secret", "a.txt"), "secret", 0},
		{"寫檔不算看圖", "edit", "completed", file(png+"edit", "edit.png"), "ok", 0},
		{"MCP 截圖", "execute", "completed", "", offload(mine), 1},
		{"指到別的對話", "execute", "completed", "", offload(other), 0},
		{"指到任意檔案", "execute", "completed", "", offload(file(png+"private", "private.png")), 0},
		{"用上層目錄繞出去", "execute", "completed", "", "[Resource offloaded to file:///" + filepath.ToSlash(dir) + "/brain/sess-1/../../private.png]", 0},
		{"檔案內容提到這行字", "read", "completed", file("x", "log.txt"), offload(mine), 0},
	} {
		if got := run(tc.kind, tc.status, tc.path, tc.output); got != tc.want {
			t.Errorf("%s: 顯示 %d 張，應為 %d", tc.name, got, tc.want)
		}
	}
	if s.text != "" {
		t.Errorf("圖片不該算進最後答案: %q", s.text)
	}
}
