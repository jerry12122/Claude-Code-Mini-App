package ws

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fasthttp/websocket"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
)

// 還沒有 CLI 回報時：選了模型就顯示選的；沒選就看設定檔，再不行就明說是預設，不猜名稱。
func TestSessionModelPayload(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude/settings.json", `{"model":"sonnet"}`)
	write(".codex/config.toml", "model = \"gpt-6-astra\"\n[profiles.x]\nmodel = \"other\"\n")
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	defaults := map[string]string{
		agent.TypeClaude: "sonnet", agent.TypeCodex: "gpt-6-astra", agent.TypeCursor: model.DefaultLabel,
		agent.TypeAntigravity: model.DefaultLabel, agent.TypeGemini: model.DefaultLabel, agent.TypeKiroACP: model.DefaultLabel,
	}
	for typ, fallback := range defaults {
		for _, tc := range []struct {
			name string
			sess db.Session
			want string
		}{
			{"新會話用預設", db.Session{}, fallback},
			{"新會話選了模型", db.Session{Model: "picked"}, "picked"},
			{"選擇優先於額外參數", db.Session{Model: "picked", CliExtraArgs: []string{"--model", "arg"}}, "picked"},
			{"額外參數", db.Session{CliExtraArgs: []string{"--model", "arg"}}, "arg"},
			{"CLI 回報優先", db.Session{Model: "opus", ActiveModel: "claude-opus-5-6", ActiveModelSource: "init_event"}, "claude-opus-5-6"},
			{"舊版寫入的推論值不採用", db.Session{ActiveModel: "gemini-3.8-flash-high", ActiveModelSource: "global_config"}, fallback},
		} {
			tc.sess.AgentType = typ
			if p := sessionModelPayload(&tc.sess); p == nil || p.DisplayText != tc.want {
				t.Errorf("%s %s: got %+v want %s", typ, tc.name, p, tc.want)
			}
		}
	}
	write(".codex/config.toml", "[profiles.x]\nmodel = \"other\"\n")
	if p := sessionModelPayload(&db.Session{AgentType: agent.TypeCodex}); p.DisplayText != model.DefaultLabel {
		t.Errorf("profile 區段的 model 不是預設值: %+v", p)
	}
	if p := sessionModelPayload(&db.Session{AgentType: agent.TypeTelegram}); p != nil {
		t.Errorf("沒有模型的會話不該顯示: %+v", p)
	}
}

func TestAntigravityModelUpdatesAndReconnect(t *testing.T) {
	original, err := agent.NewRunner(agent.TypeAntigravity)
	if err != nil {
		t.Fatal(err)
	}
	agent.Register(agent.TypeAntigravity, func() agent.Runner { return fakeRunner{} })
	t.Cleanup(func() { agent.Register(agent.TypeAntigravity, func() agent.Runner { return original }) })
	database, wsURL := startTestServer(t)
	sess, err := database.CreateSession("model", "", t.TempDir(), "default", agent.TypeAntigravity, []string{"--model", "original-model"}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	readModel := func(conn *websocket.Conn, typ, want string) {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			var msg serverMsg
			if err := conn.ReadJSON(&msg); err != nil {
				t.Fatalf("waiting for %s/%s: %v", typ, want, err)
			}
			if msg.Type == typ && msg.Model != nil {
				if msg.Model.DisplayText != want {
					t.Fatalf("%s model: got %s; want %s", typ, msg.Model.DisplayText, want)
				}
				return
			}
		}
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(sess.ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	readModel(conn, "sync", "original-model")
	if err := conn.WriteJSON(clientMsg{Type: "set_model", Model: "selected-model"}); err != nil {
		t.Fatal(err)
	}
	readModel(conn, "model_update", "selected-model")
	if err := conn.WriteJSON(clientMsg{Type: "input", Data: "go"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "model run complete", func() bool {
		return lastReply(database, sess.ID) == "ok:"+replyOptionsRule+"\n\ngo" && !taskIsActive(sess.ID)
	})
	conn.Close()
	reconnected, _, err := websocket.DefaultDialer.Dial(wsURL(sess.ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	readModel(reconnected, "sync", "selected-model")
	if err := reconnected.WriteJSON(clientMsg{Type: "set_model", Model: ""}); err != nil {
		t.Fatal(err)
	}
	readModel(reconnected, "model_update", "original-model")
}

func TestPersistModelUpdate(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	sess, err := database.CreateSession("m", "", "", "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}

	p := persistModelUpdate(database, sess.ID, &agent.ModelSnapshot{
		Model:       "claude-sonnet-5",
		DisplayText: "claude-sonnet-5",
		Source:      "init_event",
	})
	if p.DisplayText != "claude-sonnet-5" || p.Source != "init_event" {
		t.Fatalf("got %+v", p)
	}

	// 重選同一個模型保留回報；換成別的就清掉，畫面才不會停在舊的。
	for _, tc := range []struct{ selected, want string }{{"", "claude-sonnet-5"}, {"claude-opus-5-6", "claude-opus-5-6"}} {
		if err := database.UpdateModel(sess.ID, tc.selected); err != nil {
			t.Fatal(err)
		}
		cur, err := database.GetSession(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := sessionModelPayload(cur); got == nil || got.DisplayText != tc.want {
			t.Fatalf("選 %q: got %+v want %s", tc.selected, got, tc.want)
		}
	}
	persistModelUpdate(database, sess.ID, &agent.ModelSnapshot{Model: "claude-sonnet-5", DisplayText: "claude-sonnet-5", Source: "init_event"})

	updated, err := database.GetSession(sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ActiveModel != "claude-sonnet-5" || updated.ActiveModelSource != "init_event" {
		t.Fatalf("db: %+v", updated)
	}
}

// 改設定要立即存檔並通知清單重抓（切走再切回來不會變回舊值）；執行中改設定不能廣播閒置。
func TestSettingSavedNotifiesAndKeepsRunning(t *testing.T) {
	database, wsURL := startTestServer(t)
	sess, err := database.CreateSession("s", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	changed := make(chan struct{}, 16)
	defer hub.Subscribe(eventsKey, func(m serverMsg) bool {
		if m.Type == "sessions_changed" {
			changed <- struct{}{}
		}
		return true
	})()
	owner := dialClient(t, wsURL(sess.ID))
	for _, step := range []struct {
		msg  map[string]any
		want func(*db.Session) bool
	}{
		{map[string]any{"type": "set_mode", "mode": "auto"}, func(s *db.Session) bool { return s.PermissionMode == "auto" }},
		{map[string]any{"type": "set_model", "model": "m1"}, func(s *db.Session) bool { return s.Model == "m1" }},
		{map[string]any{"type": "set_effort", "effort": "high"}, func(s *db.Session) bool { return s.Effort == "high" }},
		{map[string]any{"type": "set_input_mode", "mode": "shell"}, func(s *db.Session) bool { return s.InputMode == "shell" }},
	} {
		owner.send(t, step.msg)
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatalf("%v: 沒有通知會話清單更新", step.msg)
		}
		if s, err := database.GetSession(sess.ID); err != nil || !step.want(s) {
			t.Fatalf("%v: 未存檔 %+v %v", step.msg, s, err)
		}
	}

	if err := database.UpdateSessionStatus(sess.ID, db.SessionStatusRunning); err != nil {
		t.Fatal(err)
	}
	var idle atomic.Bool
	defer hub.Subscribe(sess.ID, func(m serverMsg) bool {
		if m.Type == "status" {
			idle.Store(true)
		}
		return true
	})()
	owner.send(t, map[string]any{"type": "set_effort", "effort": "low"})
	<-changed
	if idle.Load() {
		t.Fatal("執行中改設定廣播了閒置")
	}
}
