package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
)

const changeOld = "security-test-password"
const changeNew = "  New'\"\\#:$`!?中文  "

func passwordRequest(t *testing.T, base, path, token string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", base+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if bytes.Contains(data, []byte(changeOld)) || bytes.Contains(data, []byte(changeNew)) {
		t.Fatal("credential disclosed")
	}
	var result map[string]any
	_ = json.Unmarshal(data, &result)
	t.Logf("HTTP %s status=%d", path, resp.StatusCode)
	return resp.StatusCode, result
}

func passwordLogin(t *testing.T, base, pw string, want int) string {
	t.Helper()
	status, data := passwordRequest(t, base, "/auth/login", "", map[string]string{"password": pw}, nil)
	if status != want {
		t.Fatalf("login status=%d want=%d", status, want)
	}
	token, _ := data["token"].(string)
	return token
}

func TestPasswordChangeHTTP(t *testing.T) {
	base := startTestServer(t, "web:\n  password: "+changeOld+"\n")
	a, b := passwordLogin(t, base, changeOld, 200), passwordLogin(t, base, changeOld, 200)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+"/events?token="+b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	before, _ := os.ReadFile("config.yaml")
	body := map[string]string{"current_password": "wrong", "new_password": changeNew}
	status, data := passwordRequest(t, base, "/auth/password", a, body, nil)
	if status != 403 || data["code"] != "current_password_invalid" {
		t.Fatalf("wrong current status=%d code=%v", status, data["code"])
	}
	if sessionsStatus(t, base+"/sessions?token="+a) != 200 {
		t.Fatal("wrong current revoked login")
	}
	body["current_password"] = changeOld
	if os.WriteFile("config.yaml.password-migration.lock", nil, 0600) != nil {
		t.Fatal("fixture lock")
	}
	status, _ = passwordRequest(t, base, "/auth/password", a, body, nil)
	if status != 409 {
		t.Fatalf("locked disk status=%d", status)
	}
	after, _ := os.ReadFile("config.yaml")
	if !bytes.Equal(before, after) || sessionsStatus(t, base+"/sessions?token="+b) != 200 {
		t.Fatal("failed write changed file or tokens")
	}
	if os.Remove("config.yaml.password-migration.lock") != nil {
		t.Fatal("fixture unlock")
	}
	passwordLogin(t, base, changeOld, 200)
	body["new_password"] = strings.Repeat("x", 73)
	status, _ = passwordRequest(t, base, "/auth/password", a, body, nil)
	if status != 400 {
		t.Fatalf("overlong status=%d", status)
	}
	body["new_password"] = changeNew
	status, _ = passwordRequest(t, base, "/auth/password", a, body, nil)
	if status != 200 {
		t.Fatalf("change status=%d", status)
	}
	for _, token := range []string{a, b} {
		if sessionsStatus(t, base+"/sessions?token="+token) != 401 {
			t.Fatal("old token survived")
		}
	}
	waitSecuritySocketClosed(t, conn)
	passwordLogin(t, base, changeOld, 401)
	passwordLogin(t, base, changeNew, 200)
	cfg, err := config.Load()
	if err != nil || !config.CheckPassword(cfg.Web.PasswordHash, changeNew) || config.CheckPassword(cfg.Web.PasswordHash, changeOld) {
		t.Fatal("persisted hash mismatch")
	}
	after, _ = os.ReadFile("config.yaml")
	if bytes.Contains(after, []byte(changeNew)) || bytes.Contains(after, []byte("password:")) {
		t.Fatal("plaintext persisted")
	}
}

func TestPasswordChangeRejectsOtherCredentials(t *testing.T) {
	base := startTestServer(t, "web:\n  password: "+changeOld+"\n")
	token := passwordLogin(t, base, changeOld, 200)
	body := map[string]string{"current_password": changeOld, "new_password": changeNew}
	for _, tc := range []struct {
		name, path, token string
		headers           map[string]string
		want              int
	}{
		{"missing", "/auth/password", "", nil, 401},
		{"cookie", "/auth/password", "", map[string]string{"Cookie": "session_token=" + token}, 401},
		{"query", "/auth/password?token=" + token, "", nil, 401},
		{"TG", "/auth/password", "tg_synthetic", nil, 401},
		{"guest", "/auth/password", "", map[string]string{"X-Share-Token": "synthetic"}, 401},
		{"MCP", "/auth/password", "synthetic-agent", nil, 401},
		{"invalid", "/auth/password", "invalid", nil, 401},
		{"cross origin", "/auth/password", token, map[string]string{"Origin": "https://other.invalid"}, 403},
		{"form", "/auth/password", token, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := passwordRequest(t, base, tc.path, tc.token, body, tc.headers)
			if status != tc.want {
				t.Fatalf("status=%d want=%d", status, tc.want)
			}
		})
	}
	if sessionsStatus(t, base+"/sessions?token="+token) != 200 {
		t.Fatal("negative requests revoked login")
	}
}

func TestPasswordChangeNoAuth(t *testing.T) {
	base := startTestServer(t, "no_auth: true\n")
	status, _ := passwordRequest(t, base, "/auth/password", "any", map[string]string{"current_password": changeOld, "new_password": changeNew}, nil)
	if status != 403 {
		t.Fatalf("no_auth status=%d", status)
	}
	resp, err := http.Get(base + "/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var data map[string]any
	if json.NewDecoder(resp.Body).Decode(&data) != nil || data["password_change"] != false {
		t.Fatal("no_auth exposed change UI capability")
	}
}

func TestPasswordChangeLimitsAndConflict(t *testing.T) {
	base := startTestServer(t, "web:\n  password: "+changeOld+"\n")
	token := passwordLogin(t, base, changeOld, 200)
	before, _ := os.ReadFile("config.yaml")
	body := map[string]string{"current_password": changeOld, "new_password": changeNew}
	status, _ := passwordRequest(t, base, "/auth/password", token, body, map[string]string{"X-Forwarded-For": "203.0.113.4"})
	if status != 403 {
		t.Fatalf("IP restriction=%d", status)
	}
	body["new_password"] = strings.Repeat("x", 5000)
	status, _ = passwordRequest(t, base, "/auth/password", token, body, nil)
	if status != 413 {
		t.Fatalf("oversize=%d", status)
	}
	body["new_password"] = changeNew
	// 真檔案已改為另一個 hash；不可覆蓋或採用它到目前 App。
	other, err := config.HashPassword("external-synthetic")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SavePasswordHash(cfg.Web.PasswordHash, other) != nil {
		t.Fatal("fixture external edit")
	}
	external, _ := os.ReadFile("config.yaml")
	status, _ = passwordRequest(t, base, "/auth/password", token, body, nil)
	after, _ := os.ReadFile("config.yaml")
	if status != 409 || !bytes.Equal(external, after) || sessionsStatus(t, base+"/sessions?token="+token) != 200 {
		t.Fatal("conflict damaged state")
	}
	passwordLogin(t, base, changeOld, 200)
	if os.WriteFile("config.yaml", before, 0600) != nil {
		t.Fatal("restore own synthetic fixture")
	}
	// 原 limiter 按真來源 IP 計數，不因 wrong-current=403 而漏計。
	body["current_password"] = "wrong"
	limited := false
	for i := 0; i < 30; i++ {
		status, _ = passwordRequest(t, base, "/auth/password", token, body, nil)
		if status == 429 {
			limited = true
			break
		}
		if status != 403 {
			t.Fatalf("wrong current status=%d", status)
		}
	}
	if !limited || sessionsStatus(t, base+"/sessions?token="+token) != 200 {
		t.Fatal("rate limit missing or revoked existing login")
	}
}

func TestPasswordChangePreservesOtherTrust(t *testing.T) {
	base := startTestServer(t, "bot_token: bot-secret\nwhitelist_tg_ids: [123]\nmcp_token: synthetic-agent\nweb:\n  password: "+changeOld+"\n")
	web := passwordLogin(t, base, changeOld, 200)
	status, data := passwordRequest(t, base, "/auth/telegram", "", nil, map[string]string{"X-Telegram-Init-Data": signInitData("bot-secret", `{"id":123}`)})
	tgToken, _ := data["token"].(string)
	if status != 200 || tgToken == "" {
		t.Fatal("TG fixture")
	}
	body := map[string]string{"current_password": changeOld, "new_password": changeNew}
	for _, token := range []string{tgToken, "synthetic-agent"} {
		status, _ = passwordRequest(t, base, "/auth/password", token, body, nil)
		if status != 401 {
			t.Fatal("non-web credential authorized change")
		}
	}
	status, sess := passwordRequest(t, base, "/sessions", web, map[string]string{"name": "keep history", "work_dir": "."}, nil)
	id, _ := sess["id"].(string)
	if status != 201 || id == "" {
		t.Fatal("session fixture")
	}
	status, share := passwordRequest(t, base, "/sessions/"+id+"/shares", web, map[string]string{}, nil)
	shareToken, _ := share["token"].(string)
	if status != 201 || shareToken == "" {
		t.Fatal("share fixture")
	}
	pin, _ := share["pin"].(string)
	status, joined := passwordRequest(t, base, "/share/"+shareToken+"/join", "", map[string]string{"pin": pin, "nickname": "synthetic guest"}, nil)
	guest, _ := joined["guest_token"].(string)
	if status != 200 || guest == "" {
		t.Fatal("guest fixture")
	}
	status, _ = passwordRequest(t, base, "/auth/password", "", body, map[string]string{"X-Share-Token": guest})
	if status != 401 {
		t.Fatal("real guest token authorized change")
	}
	status, _ = passwordRequest(t, base, "/auth/password", web, body, nil)
	if status != 200 {
		t.Fatal("change failed")
	}
	for _, token := range []string{tgToken, "synthetic-agent"} {
		if sessionsStatus(t, base+"/sessions?token="+token) == 200 {
			continue
		}
		req, _ := http.NewRequest("GET", base+"/sessions", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatal("other trust revoked")
		}
	}
	req, _ := http.NewRequest("GET", base+"/share/"+shareToken, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal("share changed")
	}
	newToken := passwordLogin(t, base, changeNew, 200)
	resp, err = http.Get(base + "/sessions?token=" + newToken)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(raw, []byte(id)) {
		t.Fatal("history/session lost")
	}
	req, _ = http.NewRequest("GET", base+"/guest/me", nil)
	req.Header.Set("X-Share-Token", guest)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal("guest credential revoked")
	}
}

func TestPasswordChangeSetupRestart(t *testing.T) {
	srv, port, dir := newSetupForSave(t, setupOptions{startNormal: isolatedPasswordStart})
	body := mustSetupJSON(t, config.SetupInput{Password: changeOld, Port: port, DBPath: dir + "/synthetic.db"})
	status, _ := setupPost(t, srv.URL()+"/setup/save", hostFor(port), setupTokenFromURL(t, srv.EntryURL()), body)
	if status != 200 {
		t.Fatal("setup failed")
	}
	token := passwordLogin(t, srv.URL(), changeOld, 200)
	status, _ = passwordRequest(t, srv.URL(), "/auth/password", token, map[string]string{"current_password": changeOld, "new_password": changeNew}, nil)
	if status != 200 {
		t.Fatalf("change=%d", status)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// 先關掉客戶端的閒置 keep-alive 連線：伺服器若在連線轉為閒置前就開始關機，會等到逾時才放掉它。
	http.DefaultClient.CloseIdleConnections()
	if srv.Shutdown(ctx) != nil {
		t.Fatal("shutdown")
	}
	restarted, err := isolatedPasswordStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Shutdown(ctx)
	passwordLogin(t, restarted.URL(), changeNew, 200)
	passwordLogin(t, restarted.URL(), changeOld, 401)
}
