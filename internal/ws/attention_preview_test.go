package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestPlainPreview(t *testing.T) {
	for in, want := range map[string]string{
		"## 結果\n\n**修好了**：手機可以[登入](https://x.y)。\n\n- 改了 `a.go`\n": "修好了：手機可以登入。 改了 a.go",
		"要合併嗎？\n```miniapp-options\n好\n先不要\n```":                   "要合併嗎？",
		"| 項目 | 狀態 |\n|---|---|\n| a | b |\n\n---\n都過了":            "都過了",
		"![screenshot](a.png)\n看圖":                                 "看圖",
		"# 只有標題":                                                   "只有標題",
		"#123 已經合併":                                                "#123 已經合併",
		"1. 先做\n2. 再做":                                             "1. 先做 2. 再做",
		"":                                                         "",
	} {
		if got := plainPreview(in); got != want {
			t.Errorf("%q\n得到 %q\n應為 %q", in, got, want)
		}
	}
}

func TestPermissionPreview(t *testing.T) {
	for in, want := range map[string]string{
		`[{"tool_name":"Bash","tool_input":{"command":"git push\n origin","description":"看看狀態"}}]`:                    "想執行：git push origin",
		`[{"tool_name":"Bash","tool_input":{"command":"rm x"},"review":{"summary":"刪掉照片"}}]`:                          "刪掉照片",
		`[{"tool_name":"Edit","tool_input":{"file_path":"/repo/src/login.js"}},{"tool_name":"Bash","tool_input":{}}]`: "想修改 login.js（共 2 項）",
		`[{"tool_name":"mcp__x__send"}]`: "想使用 mcp__x__send",
		`[]`:                             "",
		``:                               "",
	} {
		if got := permissionPreview([]byte(in)); got != want {
			t.Errorf("%s\n得到 %q\n應為 %q", in, got, want)
		}
	}
}

func TestAttentionPreviewBySessionState(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/preview.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("a", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "claude", "**好了**", ""); err != nil {
		t.Fatal(err)
	}
	check := func(name, want string, set func(*db.Session)) {
		t.Helper()
		x := *s
		x.Status = db.SessionStatusIdle
		set(&x)
		if got := AttentionPreview(database, &x); got != want {
			t.Errorf("%s：得到 %q，應為 %q", name, got, want)
		}
	}
	check("看過了不填", "", func(x *db.Session) { x.UnreadCount = 0 })
	check("未讀", "好了", func(x *db.Session) { x.UnreadCount = 1 })
	check("待回看", "好了", func(x *db.Session) { x.UnreadCount, x.ManualUnread = 0, true })
	check("失敗", "出錯了：額度用完", func(x *db.Session) { x.UnreadCount, x.LastErrorText = 1, "額度用完" })
	check("聊天室不外露內容", "", func(x *db.Session) { x.UnreadCount, x.AgentType = 1, agent.TypeTelegram })
	check("指令確認", "想執行：npm test", func(x *db.Session) {
		x.Status, x.ShellPending = db.SessionStatusAwaitingShellConfirm, `{"line":"npm test"}`
	})
	check("授權", "想執行：git push", func(x *db.Session) {
		x.Status, x.PendingDenials = db.SessionStatusAwaitingConfirm, `[{"tool_name":"Bash","tool_input":{"command":"git push"}}]`
	})
}
