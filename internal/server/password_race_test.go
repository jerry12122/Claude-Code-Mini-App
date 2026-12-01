package server

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"golang.org/x/crypto/bcrypt"
)

func passwordTestApp(t *testing.T, persist func(string, string) error) (*fiber.App, *webPassword, string) {
	t.Helper()
	hash, _ := bcrypt.GenerateFromPassword([]byte(changeOld), bcrypt.MinCost)
	p := &webPassword{hash: string(hash), sessions: auth.NewStore(time.Hour), persist: persist}
	token, _ := p.sessions.Create(0)
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	nets, _ := auth.ParseCIDRs([]string{"0.0.0.0/0"})
	p.register(app, &config.Config{}, nets)
	return app, p, token
}

func passwordTestPost(t *testing.T, app *fiber.App, token string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", "http://example.test/auth/password", strings.NewReader(`{"current_password":"security-test-password","new_password":"synthetic-new"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req, 5000)
	if err != nil {
		t.Logf("isolated Fiber request error type: %T", err)
		return 0
	}
	defer res.Body.Close()
	return res.StatusCode
}

func TestPasswordChangeLoginInterleavings(t *testing.T) {
	t.Run("change before old login", func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		app, p, token := passwordTestApp(t, func(string, string) error { close(entered); <-release; return nil })
		changed := make(chan int, 1)
		go func() { changed <- passwordTestPost(t, app, token) }()
		select {
		case <-entered:
		case status := <-changed:
			t.Fatalf("request never reached persistence: status=%d", status)
		case <-time.After(3 * time.Second):
			t.Fatal("persistence barrier not reached")
		}
		started := make(chan struct{})
		login := make(chan bool, 1)
		go func() {
			close(started)
			valid, _ := p.login(changeOld, func() error { _, err := p.sessions.Create(0); return err })
			login <- valid
		}()
		<-started
		close(release)
		if <-changed != 200 || <-login {
			t.Fatal("old password login survived completed change")
		}
	})
	t.Run("login issuing before change", func(t *testing.T) {
		app, p, token := passwordTestApp(t, func(string, string) error { return nil })
		entered, release := make(chan struct{}), make(chan struct{})
		issued := make(chan string, 1)
		go func() {
			p.login(changeOld, func() error { close(entered); <-release; old, err := p.sessions.Create(0); issued <- old; return err })
		}()
		<-entered
		started := make(chan struct{})
		changed := make(chan int, 1)
		go func() { close(started); changed <- passwordTestPost(t, app, token) }()
		<-started
		close(release)
		old := <-issued
		if <-changed != 200 {
			t.Fatal("change failed")
		}
		if valid, _ := p.sessions.Validate(old); valid {
			t.Fatal("token created by old login escaped revocation")
		}
	})
}

func TestPasswordChangeConcurrentAndFailure(t *testing.T) {
	t.Run("expired web session", func(t *testing.T) {
		app, p, _ := passwordTestApp(t, func(string, string) error { t.Error("expired token reached persistence"); return nil })
		p.sessions = auth.NewStore(-time.Second)
		expired, _ := p.sessions.Create(0)
		if passwordTestPost(t, app, expired) != 401 {
			t.Fatal("expired web session authorized change")
		}
	})
	t.Run("two changes one commit", func(t *testing.T) {
		commits := 0
		app, p, token := passwordTestApp(t, func(string, string) error { commits++; return nil })
		start := make(chan struct{})
		results := make(chan int, 2)
		for i := 0; i < 2; i++ {
			go func() { <-start; results <- passwordTestPost(t, app, token) }()
		}
		close(start)
		a, b := <-results, <-results
		if !(a == 200 && b == 401 || a == 401 && b == 200) || commits != 1 {
			t.Fatalf("statuses=%d/%d commits=%d", a, b, commits)
		}
		valid, _ := p.login("synthetic-new", func() error { return nil })
		if !valid {
			t.Fatal("runtime hash not updated")
		}
	})
	t.Run("persist error keeps runtime and tokens", func(t *testing.T) {
		app, p, token := passwordTestApp(t, func(string, string) error { return errors.New("private synthetic detail") })
		_, signal, _ := p.sessions.Lifetime(token)
		if passwordTestPost(t, app, token) != 409 {
			t.Fatal("write failure accepted")
		}
		valid, _ := p.login(changeOld, func() error { return nil })
		if !valid {
			t.Fatal("failed persistence changed runtime hash")
		}
		if valid, _ := p.sessions.Validate(token); !valid {
			t.Fatal("write failure revoked token")
		}
		select {
		case <-signal:
			t.Fatal("write failure revoked websocket")
		default:
		}
	})
}
