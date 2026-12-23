package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type fakeDesktopAutostart struct {
	mu      sync.Mutex
	enabled bool
	sets    int
}

func (f *fakeDesktopAutostart) Status() (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := "off"
	if f.enabled {
		state = "on"
	}
	return map[string]any{"state": state, "enabled": f.enabled}, nil
}

func (f *fakeDesktopAutostart) Set(enabled bool) (any, error) {
	f.mu.Lock()
	f.enabled = enabled
	f.sets++
	f.mu.Unlock()
	return f.Status()
}

func (f *fakeDesktopAutostart) setCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sets
}

func newDesktopAutostartApp(t *testing.T, a DesktopAutostart) *fiber.App {
	t.Helper()
	SetDesktopAutostart(a)
	t.Cleanup(func() { SetDesktopAutostart(nil) })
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
	registerDesktopAutostartRoutes(app, auth)
	return app
}

func doDesktopAutostart(t *testing.T, app *fiber.App, method, body string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, "/desktop-autostart", strings.NewReader(body))
	req.Host = "miniapp.test"
	if method == http.MethodPut {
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

func TestDesktopAutostartUnsupportedWithoutDesktop(t *testing.T) {
	app := newDesktopAutostartApp(t, nil)
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		code, out := doDesktopAutostart(t, app, method, `{"enabled":true}`, nil)
		if code != http.StatusNotFound || out["code"] != "desktop_autostart_unsupported" {
			t.Fatalf("%s = %d %v, want 404 desktop_autostart_unsupported", method, code, out)
		}
	}
}

func TestDesktopAutostartOwnerReadAndWrite(t *testing.T) {
	f := &fakeDesktopAutostart{}
	app := newDesktopAutostartApp(t, f)
	code, out := doDesktopAutostart(t, app, http.MethodGet, "", nil)
	if code != http.StatusOK || out["state"] != "off" {
		t.Fatalf("GET = %d %v", code, out)
	}
	code, out = doDesktopAutostart(t, app, http.MethodPut, `{"enabled":true}`, map[string]string{"Origin": "http://miniapp.test"})
	if code != http.StatusOK || out["state"] != "on" || out["enabled"] != true {
		t.Fatalf("PUT = %d %v", code, out)
	}
	if f.setCount() != 1 {
		t.Fatalf("Set 呼叫 %d 次", f.setCount())
	}
}

func TestDesktopAutostartRejectsGuestsAndAgents(t *testing.T) {
	f := &fakeDesktopAutostart{}
	app := newDesktopAutostartApp(t, f)
	for _, role := range []string{"guest", "mcp"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			code, _ := doDesktopAutostart(t, app, method, `{"enabled":true}`, map[string]string{"X-Test-Role": role, "Origin": "http://miniapp.test"})
			if code != http.StatusForbidden {
				t.Fatalf("%s %s = %d, want 403", role, method, code)
			}
		}
	}
	if f.setCount() != 0 {
		t.Fatalf("不該寫入，Set 呼叫 %d 次", f.setCount())
	}
}

func TestDesktopAutostartRejectsCrossSiteWrites(t *testing.T) {
	f := &fakeDesktopAutostart{}
	app := newDesktopAutostartApp(t, f)
	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"other origin", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"cross-site fetch", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"form body", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"no content type", map[string]string{"Content-Type": ""}, http.StatusUnsupportedMediaType},
	}
	for _, tc := range cases {
		code, _ := doDesktopAutostart(t, app, http.MethodPut, `{"enabled":true}`, tc.headers)
		if code != tc.want {
			t.Fatalf("%s = %d, want %d", tc.name, code, tc.want)
		}
	}
	if f.setCount() != 0 {
		t.Fatalf("不該寫入，Set 呼叫 %d 次", f.setCount())
	}
}

func TestDesktopAutostartGuestRouteDenied(t *testing.T) {
	env := newGuestEnv(t)
	sess := env.session("s")
	token, _ := env.guest(sess.ID, db.ShareRoleEditor, db.ShareModeLive, "guest")

	f := &fakeDesktopAutostart{}
	SetDesktopAutostart(f)
	t.Cleanup(func() { SetDesktopAutostart(nil) })
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	auth := func(c *fiber.Ctx) error {
		if tok := guestToken(c); tok != "" {
			return guestAuth(env.database, c, tok)
		}
		return c.Next()
	}
	registerDesktopAutostartRoutes(app, auth)

	req := httptest.NewRequest(http.MethodGet, "/desktop-autostart", nil)
	req.Header.Set("X-Share-Token", token)
	res, err := app.Test(req, -1)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("guest GET = %d, want 403", res.StatusCode)
	}
}

type rejectingAutostart struct{}

func (rejectingAutostart) Status() (any, error) { return map[string]any{"state": "off"}, nil }
func (rejectingAutostart) Set(bool) (any, error) {
	return nil, DesktopAutostartRejected(errors.New("開發用的暫存執行檔不能設成開機啟動，請改用安裝版或便攜版"))
}

func TestDesktopAutostartRejectedIsBadRequest(t *testing.T) {
	app := newDesktopAutostartApp(t, rejectingAutostart{})
	code, out := doDesktopAutostart(t, app, http.MethodPut, `{"enabled":true}`, map[string]string{"Origin": "http://miniapp.test"})
	if code != http.StatusBadRequest || out["code"] != "desktop_autostart_rejected" {
		t.Fatalf("PUT = %d %v", code, out)
	}
}
