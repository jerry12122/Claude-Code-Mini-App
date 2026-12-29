package codex

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// 事件格式取自 codex-cli 0.169.1 的真實輸出。
func TestChatShowsImages(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	png := func(tag string) string { return "\x89PNG\r\n\x1a\n" + tag }
	file := func(name, tag string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(png(tag)), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	b64 := func(tag string) string { return base64.StdEncoding.EncodeToString([]byte(png(tag))) }
	st := &appServerTurnState{threadID: "t", turnID: "u", streamedItems: map[string]bool{}}
	send := func(method string, item map[string]any) string {
		raw, _ := json.Marshal(map[string]any{"threadId": "t", "turnId": "u", "item": item})
		var out strings.Builder
		_, _ = handleChatMessage(nil, rpcMessage{Method: method, Params: raw}, st, func(e agent.Event) {
			if e.Type == agent.EventDelta {
				out.WriteString(e.Text)
			}
		})
		return out.String()
	}

	view := map[string]any{"type": "imageView", "id": "1", "path": file("view.png", "view")}
	if got := send("item/started", view); got != "" {
		t.Errorf("開始時不該顯示: %q", got)
	}
	mcp := func(content ...any) map[string]any {
		return map[string]any{"type": "mcpToolCall", "id": "2", "server": "s", "tool": "shot", "status": "completed", "result": map[string]any{"content": content}}
	}
	image := func(tag string) any {
		return map[string]any{"type": "image", "mimeType": "image/png", "data": b64(tag)}
	}
	for name, tc := range map[string]struct {
		item map[string]any
		want int
	}{
		"看圖":          {view, 1},
		"MCP 兩張圖":     {mcp(map[string]any{"type": "text", "text": "done"}, image("a"), image("b")), 2},
		"MCP 只有文字":    {mcp(map[string]any{"type": "text", "text": "done"}), 0},
		"MCP 失敗":      {map[string]any{"type": "mcpToolCall", "id": "3", "status": "failed", "result": nil}, 0},
		"產生圖片（檔案）":    {map[string]any{"type": "imageGeneration", "id": "4", "status": "completed", "savedPath": file("gen.png", "gen"), "result": b64("gen")}, 1},
		"產生圖片（內嵌）":    {map[string]any{"type": "imageGeneration", "id": "5", "status": "completed", "savedPath": nil, "result": b64("inline")}, 1},
		"產生圖片（只有代號）":  {map[string]any{"type": "imageGeneration", "id": "6", "status": "completed", "fileId": "f"}, 0},
		"指令輸出不受新欄位影響": {map[string]any{"type": "commandExecution", "id": "7", "command": "ls", "status": "completed"}, 0},
	} {
		if got := send("item/completed", tc.item); strings.Count(got, "![screenshot](/uploads/") != tc.want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := send("item/completed", view); got != "" {
		t.Errorf("同一張圖不該重複: %q", got)
	}
}

// 約 6MB 的截圖編成 base64 後超過以前的 4MB 單行上限，會讓整個回合中斷。
func TestAppServerReadsLargeImageLine(t *testing.T) {
	r, w := io.Pipe()
	c := &appServerClient{eventsCh: make(chan rpcMessage, 1)}
	go func() {
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","method":"item/completed","params":{"d":"`+strings.Repeat("A", 8<<20)+"\"}}\n")
		_ = w.Close()
	}()
	c.readLoop(r)
	if err := c.getReadErr(); err != nil || len(c.eventsCh) != 1 {
		t.Fatalf("讀取中斷: %v", err)
	}
}
