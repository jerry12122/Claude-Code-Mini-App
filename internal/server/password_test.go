package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"golang.org/x/crypto/bcrypt"
)

func isolatedPasswordStart(ctx context.Context) (*Server, error) {
	return StartIsolated(ctx, func(context.Context, string) (quota.Snapshot, error) { return quota.Snapshot{DisplayText: "—"}, nil }, "", quota.Snapshot{})
}

func TestPasswordBcryptHTTP(t *testing.T) {
	punct := ""
	for c := byte(33); c <= 126; c++ {
		if c < '0' || c > '9' && c < 'A' || c > 'Z' && c < 'a' || c > 'z' {
			punct += string(c)
		}
	}
	for _, tc := range []struct {
		name, pw    string
		legacyShort bool
	}{
		{"all ASCII punctuation spaces Unicode", "  abcdefgh" + punct + "中文  ", false},
		{"72 byte prefix", strings.Repeat("x", 72), false},
		{"existing short hash", ":", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			port := freePort(t)
			var raw []byte
			if tc.legacyShort {
				hash, err := bcrypt.GenerateFromPassword([]byte(tc.pw), bcrypt.MinCost)
				if err != nil {
					t.Fatal(err)
				}
				raw = []byte("web:\n  password_hash: '" + string(hash) + "'\nserver:\n  port: " + itoa(port) + "\ndb:\n  path: ./synthetic.db\n")
			} else {
				var err error
				raw, err = config.RenderConfig(config.SetupInput{Password: tc.pw, Port: port, DBPath: filepath.Join(dir, "synthetic.db")})
				if err != nil {
					t.Fatal("render failed")
				}
			}
			if config.WriteNew(filepath.Join(dir, "config.yaml"), raw) != nil {
				t.Fatal("fixture write")
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal("fixture load")
			}
			srv, err := isolatedPasswordStart(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("owned isolated HTTP pid=%d port=%d", os.Getpid(), port)
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				// 先關掉客戶端的閒置 keep-alive 連線：伺服器若在連線轉為閒置前就開始關機，會等到逾時才放掉它。
				http.DefaultClient.CloseIdleConnections()
				if srv.Shutdown(ctx) != nil {
					t.Error("shutdown failed")
				}
			}()
			for i, attempt := range []struct {
				pw   string
				want int
			}{{tc.pw, 200}, {"wrong password", 401}, {cfg.Web.PasswordHash, 401}, {tc.pw + "x", 401}, {strings.Repeat("x", 73), 400}} {
				if len(attempt.pw) > 72 {
					attempt.want = 400
				}
				body, _ := json.Marshal(map[string]string{"password": attempt.pw})
				req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/auth/login", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Forwarded-For", "127.0.0."+itoa(i+2))
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				response, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != attempt.want {
					t.Errorf("attempt %d status=%d want=%d", i, resp.StatusCode, attempt.want)
				}
				if bytes.Contains(response, []byte(tc.pw)) && len(tc.pw) > 1 {
					t.Fatal("response leaked password")
				}
				if len(attempt.pw) > 72 && !bytes.Contains(response, []byte("72")) {
					t.Error("missing byte-limit explanation")
				}
			}
			stored, _ := os.ReadFile(filepath.Join(dir, "config.yaml"))
			if bytes.Contains(stored, []byte("password:")) {
				t.Fatal("plaintext field on disk")
			}
		})
	}
}

func TestPasswordSetupJSONHTTP(t *testing.T) {
	const pw = "  abcdefgh'\"\\#:$`!?中文  "
	srv, port, dir := newSetupForSave(t, setupOptions{startNormal: isolatedPasswordStart})
	request := mustSetupJSON(t, config.SetupInput{Password: pw, Port: port, DBPath: filepath.Join(dir, "synthetic.db")})
	status, response := setupPost(t, srv.URL()+"/setup/save", hostFor(port), setupTokenFromURL(t, srv.EntryURL()), request)
	if status != 200 || bytes.Contains(response, []byte(pw)) {
		t.Fatal("setup HTTP failed or disclosed password")
	}
	cfg, err := config.Load()
	if err != nil || cfg.Web.Password != "" || !config.CheckPassword(cfg.Web.PasswordHash, pw) || config.CheckPassword(cfg.Web.PasswordHash, strings.TrimSpace(pw)) {
		t.Fatal("setup JSON did not preserve exact password bytes in hash")
	}
	body, _ := json.Marshal(map[string]string{"password": pw})
	req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || bytes.Contains(raw, []byte(pw)) {
		t.Fatal("setup-to-login HTTP round trip failed or disclosed password")
	}
}
