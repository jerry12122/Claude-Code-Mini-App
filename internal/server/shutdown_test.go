package server

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
)

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func captureLog(t *testing.T) *logBuffer {
	t.Helper()
	prev, buf := slog.Default(), &logBuffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

const testPhoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15"

// 關閉時要先讓進行中的回合把結果寫回資料庫，才能關資料庫。
func TestShutdownSavesInterruptedTurn(t *testing.T) {
	runner := &e2eRunner{gate: make(chan error), enter: make(chan struct{})}
	useE2ERunner(t, runner)
	logs := captureLog(t)
	var id string
	refresh := func(context.Context, string) (quota.Snapshot, error) { return quotaSessionSnap(10, ""), nil }
	database, srv := startQuotaE2EServer(t, refresh, quota.Snapshot{}, func(d *db.DB) {
		id = newNamedQuotaSession(t, d, t.TempDir(), "shutdown").ID
	})
	conn, _, err := websocket.DefaultDialer.Dial(strings.Replace(srv.URL(), "http", "ws", 1)+"/sessions/"+id+"/ws", map[string][]string{"User-Agent": {testPhoneUA}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]any{"type": "input", "data": "block", "request_id": "r1"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runner.enter:
	case <-time.After(5 * time.Second):
		t.Fatal("回合沒有開始")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if s, err := database.GetSession(id); err != nil || s.Status != db.SessionStatusIdle {
		t.Fatalf("會話狀態應寫回 idle：%+v err=%v", s, err)
	}
	msgs, err := database.ListMessages(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Status == db.MessageStatusPending {
			t.Fatalf("被中斷的訊息仍是 pending：%+v", m)
		}
	}
	if out := logs.String(); strings.Contains(out, "database is closed") {
		t.Fatalf("資料庫比回合先關：\n%s", out)
	}
}

func TestSocketLogsDeviceAndReason(t *testing.T) {
	useE2ERunner(t, quotaFakeRunner{})
	logs := captureLog(t)
	var id string
	refresh := func(context.Context, string) (quota.Snapshot, error) { return quotaSessionSnap(10, ""), nil }
	_, srv := startQuotaE2EServer(t, refresh, quota.Snapshot{}, func(d *db.DB) {
		id = newNamedQuotaSession(t, d, t.TempDir(), "log").ID
	})
	conn, _, err := websocket.DefaultDialer.Dial(strings.Replace(srv.URL(), "http", "ws", 1)+"/sessions/"+id+"/ws", map[string][]string{"User-Agent": {testPhoneUA}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, ""), time.Now().Add(time.Second))
	// 等伺服器回覆關閉再切斷；太早切，伺服器看到的會是連線中斷而不是 1001。
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for err = nil; err == nil; {
		_, _, err = conn.ReadMessage()
	}
	conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(logs.String(), "disconnected") {
		time.Sleep(20 * time.Millisecond)
	}
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, "disconnected") {
			if !strings.Contains(line, "127.0.0.1 iPhone; CPU iPhone OS 26_1") || !strings.Contains(line, "1001") {
				t.Fatalf("斷線紀錄缺裝置或原因：%s", line)
			}
			return
		}
	}
	t.Fatalf("沒有斷線紀錄：\n%s", logs.String())
}

func TestRejectedSocketIsLogged(t *testing.T) {
	logs := captureLog(t)
	app := fiber.New()
	for path, status := range map[string]int{"/gone": 401, "/locked": 423} {
		app.Get(path, noteSocketClient, func(c *fiber.Ctx) error { return fiber.NewError(status) })
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("User-Agent", testPhoneUA)
		if _, err := app.Test(req); err != nil {
			t.Fatal(err)
		}
	}
	out := logs.String()
	if !strings.Contains(out, "status=401") || !strings.Contains(out, "iPhone") {
		t.Fatalf("被拒的連線沒有記錄：%s", out)
	}
	if strings.Contains(out, "423") {
		t.Fatalf("鎖定中前端會一直重試，不應逐次記錄：%s", out)
	}
}

func TestSocketDevice(t *testing.T) {
	for ua, want := range map[string]string{
		testPhoneUA:                     "iPhone; CPU iPhone OS 26_1 like Mac OS X",
		"curl/8.0":                      "curl/8.0",
		"":                              "",
		"x (" + strings.Repeat("字", 99): strings.Repeat("字", 60),
	} {
		if got := socketDevice(ua); got != want {
			t.Errorf("socketDevice(%q) = %q，預期 %q", ua, got, want)
		}
	}
}
