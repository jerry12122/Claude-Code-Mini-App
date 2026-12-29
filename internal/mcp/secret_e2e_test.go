package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	fiberws "github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/nacl/box"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

type e2eLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *e2eLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *e2eLog) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// 全程：MCP request_secret → 真實 WebSocket 擁有者連線收到卡片 → 加密提交 → run_with_secret 執行 → 輸出遮罩。
// 同時確認資料表筆數、日誌、所有工具回傳與所有 WS 訊息都不含密文。
func TestSecretE2E(t *testing.T) {
	const secret = "hunter2-e2e-canary"
	e := newSecretEnv(t, "e2e")
	logs := &e2eLog{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	var woke []string
	var wokeMu sync.Mutex
	t.Cleanup(ws.SetSecretWake(func(_, text string) { wokeMu.Lock(); woke = append(woke, text); wokeMu.Unlock() }))

	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Get("/sessions/:id/ws", fiberws.New(ws.NewHandler(e.d.db, "", ws.ShellOpts{}, nil, tg.NotifyConfig{})))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })

	conn, _, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/sessions/"+e.s.ID+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	frames := make(chan map[string]any, 64)
	var raw []string
	var rawMu sync.Mutex
	go func() {
		for {
			_, b, err := conn.ReadMessage()
			if err != nil {
				close(frames)
				return
			}
			rawMu.Lock()
			raw = append(raw, string(b))
			rawMu.Unlock()
			var m map[string]any
			if json.Unmarshal(b, &m) == nil {
				frames <- m
			}
		}
	}()
	next := func(typ string) map[string]any {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			select {
			case m, ok := <-frames:
				if !ok {
					t.Fatalf("連線關閉，沒等到 %s", typ)
				}
				if m["type"] == typ {
					return m
				}
			case <-timeout:
				t.Fatalf("逾時沒等到 %s", typ)
			}
		}
	}
	next("sync")
	msgsBefore, _ := e.d.db.ListMessages(e.s.ID)
	queueBefore, _ := e.d.db.CountQueuedMessages(e.s.ID)

	var toolResults []string
	record := func(v any) { b, _ := json.Marshal(v); toolResults = append(toolResults, string(b)) }

	// 1. agent 要密文
	_, req, err := e.d.requestSecret(context.Background(), nil, requestSecretIn{SessionID: e.s.ID, SecretID: "sudo-main", Description: "e2e"})
	if err != nil || req.Status != "pending" {
		t.Fatalf("req=%+v err=%v", req, err)
	}
	record(req)

	// 2. 使用者端收到卡片、加密、提交
	sp := next("secret_prompt")["secret_prompt"].(map[string]any)
	srvPubRaw, _ := base64.StdEncoding.DecodeString(sp["server_public_key"].(string))
	var srvPub [32]byte
	copy(srvPub[:], srvPubRaw)
	cPub, cPriv, _ := box.GenerateKey(rand.Reader)
	var nonce [24]byte
	_, _ = rand.Read(nonce[:])
	ct := box.Seal(nil, []byte(secret), &nonce, &srvPub, cPriv)
	if err := conn.WriteJSON(map[string]any{
		"type": "secret_submit", "prompt_id": sp["prompt_id"],
		"client_public_key": base64.StdEncoding.EncodeToString(cPub[:]),
		"nonce":             base64.StdEncoding.EncodeToString(nonce[:]),
		"ciphertext":        base64.StdEncoding.EncodeToString(ct),
		"ttl_seconds":       300, "single_use": false,
	}); err != nil {
		t.Fatal(err)
	}
	if done := next("secret_prompt_done")["secret_prompt"].(map[string]any); done["status"] != "stored" {
		t.Fatalf("done=%v", done)
	}

	// 3. agent 看到 stored，列出，並用密文執行
	_, req, _ = e.d.requestSecret(context.Background(), nil, requestSecretIn{SessionID: e.s.ID, SecretID: "sudo-main"})
	if req.Status != "stored" {
		t.Fatalf("req=%+v", req)
	}
	record(req)
	_, list, _ := e.d.listSecrets(context.Background(), nil, struct{}{})
	record(list)
	in := runWithSecretIn{SecretID: "sudo-main", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN", Description: "讀取測試值"}
	out, err := e.run(in)
	if err != nil || out.Status != "approval_pending" {
		t.Fatalf("第一次使用應先要求核准: out=%+v err=%v", out, err)
	}
	record(out)
	card := next("command_approval")["approval"].(map[string]any)
	if card["purpose"] != "讀取測試值" || card["remember"] == nil {
		t.Fatalf("核准卡應有說明與可記住的用途: %v", card)
	}
	if err := conn.WriteJSON(map[string]any{"type": "command_approval_decision", "approval_id": card["approval_id"], "allow": true, "remember": true}); err != nil {
		t.Fatal(err)
	}
	next("command_approval_done")
	for i, args := range [][]string{nil, {"another"}} {
		in.Args = args
		out, err = e.run(in)
		if err != nil || out.Status != "completed" || out.Stdout != "password is [REDACTED]" {
			t.Fatalf("核准用途後第 %d 次應直接執行: out=%+v err=%v", i+1, out, err)
		}
		record(out)
	}

	// 4. 全程都不含密文
	msgsAfter, _ := e.d.db.ListMessages(e.s.ID)
	queueAfter, _ := e.d.db.CountQueuedMessages(e.s.ID)
	if len(msgsAfter) != len(msgsBefore) || queueAfter != queueBefore {
		t.Fatalf("資料表筆數改變: messages %d->%d queued %d->%d", len(msgsBefore), len(msgsAfter), queueBefore, queueAfter)
	}
	time.Sleep(100 * time.Millisecond)
	wokeMu.Lock()
	if len(woke) != 2 || !strings.Contains(woke[0], `"sudo-main"`) || !strings.Contains(woke[1], "已核准指令") {
		t.Fatalf("提交與核准後應各喚醒 agent 一次: %q", woke)
	}
	wokeMu.Unlock()
	rawMu.Lock()
	all := append(append([]string{logs.String()}, toolResults...), raw...)
	rawMu.Unlock()
	for _, needle := range []string{secret, base64.StdEncoding.EncodeToString(ct)} {
		for i, s := range all {
			if strings.Contains(s, needle) {
				t.Fatalf("第 %d 份輸出（0=日誌、其後為工具回傳與 WS 訊息）含有 %q", i, needle)
			}
		}
	}
}
