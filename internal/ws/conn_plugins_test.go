package ws

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// 測試執行檔自己當假外掛：記下收到的 prompt，再回報同一句。prompt 含 slowplugin 時先等 2 秒。
func init() {
	if len(os.Args) != 3 || os.Args[1] != "fake-plugin" {
		return
	}
	raw, _ := io.ReadAll(os.Stdin)
	var in struct{ Prompt string }
	_ = json.Unmarshal(raw, &in)
	f, _ := os.OpenFile(os.Args[2], os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(in.Prompt + "\n")
	_ = f.Close()
	if strings.Contains(in.Prompt, "slowplugin") {
		time.Sleep(2 * time.Second)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"systemMessage": "建議:" + in.Prompt})
	os.Exit(0)
}

type pluginRig struct {
	database *db.DB
	url      func(sessionID, guestToken string) string
	log      string
}

func newPluginRig(t *testing.T) *pluginRig {
	t.Helper()
	database, url := startShareServer(t, "mcp_agent", "room_wake")
	t.Chdir(t.TempDir())
	rig := &pluginRig{database: database, url: url, log: filepath.Join(t.TempDir(), "log")}
	hooks, err := json.Marshal(map[string]any{"hooks": map[string]any{"UserPromptSubmit": []any{map[string]any{"hooks": []any{
		map[string]any{"type": "command", "command": os.Args[0], "args": []string{"fake-plugin", rig.log}}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"coach", "off"} { // off 沒啟用，不該執行
		dir := filepath.Join("plugins", name, "hooks")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "hooks.json"), hooks, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.SetPluginEnabled("coach", true); err != nil {
		t.Fatal(err)
	}
	return rig
}

func (r *pluginRig) session(t *testing.T, agentType string) *db.Session {
	t.Helper()
	s, err := r.database.CreateSession("plugins", "", t.TempDir(), "bypassPermissions", agentType, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (r *pluginRig) ran() []string {
	raw, _ := os.ReadFile(r.log)
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func pluginMessage(requestID string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["type"] == "plugin_message" && m["request_id"] == requestID }
}

func TestPluginRunsOnceAndRepliesOnlyToSender(t *testing.T) {
	r := newPluginRig(t)
	s := r.session(t, "fakeq")
	sender, other := dialClient(t, r.url(s.ID, "")), dialClient(t, r.url(s.ID, ""))
	sender.await(t, "sync", isType("sync"))
	other.await(t, "sync", isType("sync"))
	input := map[string]any{"type": "input", "data": "i wanna build", "request_id": "r1"}
	sender.send(t, input)
	got := sender.await(t, "plugin message", pluginMessage("r1"))
	if got["value"] != "coach" || got["content"] != "建議:i wanna build" {
		t.Fatalf("got=%v", got)
	}
	sender.send(t, input) // 斷線後重送同一則
	other.send(t, input)
	time.Sleep(700 * time.Millisecond)
	if ran := r.ran(); !slices.Equal(ran, []string{"i wanna build"}) {
		t.Fatalf("執行紀錄=%q，應只有一次", ran)
	}
	if other.count(isType("plugin_message")) > 0 {
		t.Fatal("結果不該送給別的連線")
	}
	msgs, err := r.database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if strings.Contains(m.Content, "建議:") {
			t.Fatalf("外掛結果不該存進對話: %+v", m)
		}
	}
}

func TestPluginRunsForSteerAndQueuedSteer(t *testing.T) {
	r := newPluginRig(t)
	s := r.session(t, agent.TypeClaude)
	c := dialClient(t, r.url(s.ID, ""))
	c.await(t, "sync", isType("sync"))
	c.send(t, map[string]any{"type": "input", "data": "blocksteer start", "request_id": "a"})
	c.await(t, "input plugin", pluginMessage("a"))
	c.send(t, map[string]any{"type": "steer", "data": "steered", "request_id": "b"})
	c.await(t, "steer plugin", pluginMessage("b"))
	waitFor(t, "turn done", func() bool { return !taskIsActive(s.ID) })

	if err := r.database.SetQueuePaused(s.ID, true); err != nil {
		t.Fatal(err)
	}
	c.send(t, map[string]any{"type": "steer", "data": "kept paused", "request_id": "c"})
	c.await(t, "queued steer plugin", pluginMessage("c"))
	if ran := r.ran(); !slices.Equal(ran, []string{"blocksteer start", "steered", "kept paused"}) {
		t.Fatalf("執行紀錄=%q", ran)
	}
}

func TestSlowPluginDoesNotDelayAndIsReplaced(t *testing.T) {
	r := newPluginRig(t)
	s := r.session(t, "fakeq")
	c := dialClient(t, r.url(s.ID, ""))
	c.await(t, "sync", isType("sync"))
	c.send(t, map[string]any{"type": "input", "data": "slowplugin one", "request_id": "one"})
	waitFor(t, "agent 已回覆", func() bool { return strings.HasPrefix(lastReply(r.database, s.ID), "ok:slowplugin one") })
	waitFor(t, "外掛已開始", func() bool { return slices.Contains(r.ran(), "slowplugin one") })
	if c.count(pluginMessage("one")) > 0 {
		t.Fatal("外掛應該還沒結束")
	}
	c.send(t, map[string]any{"type": "input", "data": "two", "request_id": "two"})
	c.await(t, "second plugin", pluginMessage("two"))
	time.Sleep(2500 * time.Millisecond)
	if c.count(pluginMessage("one")) > 0 {
		t.Fatal("被取代的結果不該送出")
	}
}

// 只有附件的訊息不跑外掛，但上一則的結果已經沒有地方顯示，要停掉。
func TestAttachmentOnlyMessageCancelsPreviousPlugin(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &wsConn{connectionCtx: context.Background(), pluginCancel: cancel}
	h.startPlugins(clientMsg{RequestID: "r2"})
	if ctx.Err() == nil {
		t.Fatal("上一則外掛應該被取消")
	}
}

func TestPluginSkipsOtherSources(t *testing.T) {
	r := newPluginRig(t)
	send := func(url, text string) {
		t.Helper()
		c := dialClient(t, url)
		c.await(t, "sync", isType("sync"))
		c.send(t, map[string]any{"type": "input", "data": text, "request_id": text})
		c.await(t, text+" 已接受", func(m map[string]any) bool { return m["type"] == "input_accepted" && m["request_id"] == text })
	}
	guest := r.session(t, "fakeq")
	_, access := newShare(t, r.database, guest.ID, db.ShareRoleEditor, db.ShareModeLive, "訪客", time.Hour)
	send(r.url(guest.ID, access.Guest.Token), "guest")
	for _, source := range []string{"mcp_agent", "room_wake"} {
		send(r.url(r.session(t, "fakeq").ID, "")+"?fixture_source="+source, source)
	}
	send(r.url(r.session(t, "fakeq").ID, "")+"?sync_messages=0", "background")
	send(r.url(r.session(t, agent.TypeTelegram).ID, ""), "telegram")

	owner := r.session(t, "fakeq")
	c := dialClient(t, r.url(owner.ID, ""))
	c.await(t, "sync", isType("sync"))
	c.send(t, map[string]any{"type": "input", "data": " ", "request_id": "rejected"})
	c.await(t, "空白訊息被拒絕", isType("input_rejected"))
	c.send(t, map[string]any{"type": "input", "data": "owner", "request_id": "owner"})
	c.await(t, "owner plugin", pluginMessage("owner"))
	time.Sleep(500 * time.Millisecond)
	if ran := r.ran(); !slices.Equal(ran, []string{"owner"}) {
		t.Fatalf("執行紀錄=%q，應只有擁有者在聊天畫面送出的訊息", ran)
	}
}
