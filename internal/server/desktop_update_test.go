package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type fakeDesktopUpdater struct {
	mu    sync.Mutex
	calls []string
	done  chan string
}

func newFakeDesktopUpdater() *fakeDesktopUpdater {
	return &fakeDesktopUpdater{done: make(chan string, 8)}
}

func (f *fakeDesktopUpdater) Snapshot() any {
	return map[string]string{"state": "ready", "currentVersion": "1.2.3"}
}

func (f *fakeDesktopUpdater) record(name string) error {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
	f.done <- name
	return nil
}

func (f *fakeDesktopUpdater) Check(context.Context) error    { return f.record("check") }
func (f *fakeDesktopUpdater) Download(context.Context) error { return f.record("download") }
func (f *fakeDesktopUpdater) Restart(context.Context) error  { return f.record("restart") }

func (f *fakeDesktopUpdater) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// newDesktopUpdateApp 以測試用的驗證層模擬 authMiddleware 寫入的身分：
// X-Test-Role: mcp → mcp_agent；guest → share_id；其餘視為擁有者。
func newDesktopUpdateApp(t *testing.T, u DesktopUpdater) *fiber.App {
	t.Helper()
	SetDesktopUpdater(u)
	t.Cleanup(func() { SetDesktopUpdater(nil) })
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	auth := func(c *fiber.Ctx) error {
		switch c.Get("X-Test-Role") {
		case "mcp":
			c.Locals("mcp_agent", true)
		case "guest":
			c.Locals("share_id", int64(1))
		}
		return c.Next()
	}
	registerDesktopUpdateRoutes(app, auth)
	return app
}

func doDesktopUpdate(t *testing.T, app *fiber.App, method, path string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var body *strings.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, body)
	req.Host = "miniapp.test"
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
			continue
		}
		req.Header.Set(k, v)
	}
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestDesktopUpdateUnsupportedWithoutDesktop(t *testing.T) {
	app := newDesktopUpdateApp(t, nil)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/desktop-update/status"},
		{http.MethodPost, "/desktop-update/check"},
		{http.MethodPost, "/desktop-update/restart"},
	} {
		code, out := doDesktopUpdate(t, app, tc.method, tc.path, nil)
		if code != http.StatusNotFound || out["code"] != "desktop_update_unsupported" {
			t.Fatalf("%s %s = %d %v, want 404 desktop_update_unsupported", tc.method, tc.path, code, out)
		}
	}
}

func TestDesktopUpdateOwnerStatusAndActions(t *testing.T) {
	f := newFakeDesktopUpdater()
	app := newDesktopUpdateApp(t, f)

	code, out := doDesktopUpdate(t, app, http.MethodGet, "/desktop-update/status", nil)
	if code != http.StatusOK || out["state"] != "ready" || out["currentVersion"] != "1.2.3" {
		t.Fatalf("status = %d %v", code, out)
	}

	for _, action := range []string{"check", "download", "restart"} {
		code, out := doDesktopUpdate(t, app, http.MethodPost, "/desktop-update/"+action, map[string]string{"Origin": "http://miniapp.test"})
		if code != http.StatusAccepted || out["state"] != "ready" {
			t.Fatalf("%s = %d %v, want 202 with snapshot", action, code, out)
		}
		select {
		case got := <-f.done:
			if got != action {
				t.Fatalf("called %q, want %q", got, action)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s was not started", action)
		}
	}
}

func TestDesktopUpdateRejectsUnknownAction(t *testing.T) {
	f := newFakeDesktopUpdater()
	app := newDesktopUpdateApp(t, f)
	code, _ := doDesktopUpdate(t, app, http.MethodPost, "/desktop-update/install", nil)
	if code != http.StatusNotFound {
		t.Fatalf("unknown action = %d, want 404", code)
	}
	if n := f.callCount(); n != 0 {
		t.Fatalf("updater called %d times", n)
	}
}

func TestDesktopUpdateRejectsGuestsAndAgents(t *testing.T) {
	f := newFakeDesktopUpdater()
	app := newDesktopUpdateApp(t, f)
	for _, role := range []string{"guest", "mcp"} {
		for _, tc := range []struct{ method, path string }{
			{http.MethodGet, "/desktop-update/status"},
			{http.MethodPost, "/desktop-update/restart"},
		} {
			code, _ := doDesktopUpdate(t, app, tc.method, tc.path, map[string]string{"X-Test-Role": role})
			if code != http.StatusForbidden {
				t.Fatalf("%s %s %s = %d, want 403", role, tc.method, tc.path, code)
			}
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := f.callCount(); n != 0 {
		t.Fatalf("updater called %d times", n)
	}
}

// HTTPS 在前面的反向代理結束，而且代理不在 trusted_proxies：伺服器看到的是 http，瀏覽器仍標明同源。
func TestDesktopUpdateAcceptsSameOriginBehindProxy(t *testing.T) {
	app := newDesktopUpdateApp(t, newFakeDesktopUpdater())
	code, _ := doDesktopUpdate(t, app, http.MethodPost, "/desktop-update/check",
		map[string]string{"Origin": "https://miniapp.test", "Sec-Fetch-Site": "same-origin"})
	if code != http.StatusAccepted {
		t.Fatalf("同源請求 = %d, want 202", code)
	}
}

func TestDesktopUpdateRejectsCrossSiteWrites(t *testing.T) {
	f := newFakeDesktopUpdater()
	app := newDesktopUpdateApp(t, f)
	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"other origin", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"same-site subdomain", map[string]string{"Origin": "https://other.miniapp.test", "Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"cross-site fetch", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"form body", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"no content type", map[string]string{"Content-Type": ""}, http.StatusUnsupportedMediaType},
	}
	for _, tc := range cases {
		code, _ := doDesktopUpdate(t, app, http.MethodPost, "/desktop-update/restart", tc.headers)
		if code != tc.want {
			t.Fatalf("%s = %d, want %d", tc.name, code, tc.want)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := f.callCount(); n != 0 {
		t.Fatalf("updater called %d times", n)
	}
}

// 真正的 guestAuth 不會放行 /desktop-update/*（路由不綁 session），即使分享是編輯者＋即時模式也一樣。
func TestDesktopUpdateGuestRouteDenied(t *testing.T) {
	env := newGuestEnv(t)
	sess := env.session("s")
	token, _ := env.guest(sess.ID, db.ShareRoleEditor, db.ShareModeLive, "guest")

	f := newFakeDesktopUpdater()
	SetDesktopUpdater(f)
	t.Cleanup(func() { SetDesktopUpdater(nil) })
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	auth := func(c *fiber.Ctx) error {
		if tok := guestToken(c); tok != "" {
			return guestAuth(env.database, c, tok)
		}
		return c.Next()
	}
	registerDesktopUpdateRoutes(app, auth)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/desktop-update/status"},
		{http.MethodPost, "/desktop-update/restart"},
	} {
		code, _ := doDesktopUpdate(t, app, tc.method, tc.path, map[string]string{"X-Share-Token": token})
		if code != http.StatusForbidden {
			t.Fatalf("guest %s %s = %d, want 403", tc.method, tc.path, code)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := f.callCount(); n != 0 {
		t.Fatalf("updater called %d times", n)
	}
}
