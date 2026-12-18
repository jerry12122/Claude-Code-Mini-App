package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
)

const lockPassword = "security-test-password"

func lockRequest(t *testing.T, method, url, token string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, url, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if bytes.Contains(data, []byte(lockPassword)) {
		t.Fatal("回應帶出了密碼")
	}
	var out map[string]any
	if json.Unmarshal(data, &out) != nil && len(data) > 0 {
		t.Logf("非 JSON 回應 %s %d: %q", url, resp.StatusCode, data)
	}
	return resp.StatusCode, out
}

func enableAppLock(t *testing.T, base, token string) {
	t.Helper()
	status, data := lockRequest(t, "PUT", base+"/settings/app-lock", token, map[string]any{"enabled": true, "idleMinutes": 5, "lockOnHide": "telegram", "password": lockPassword})
	if status != 200 || data["enabled"] != true {
		t.Fatalf("開啟鎖定 status=%d data=%v", status, data)
	}
}

func TestAppLockWebLockUnlock(t *testing.T) {
	base := startTestServer(t, "web:\n  password: "+lockPassword+"\n")
	token := loginForSecurityTest(t, base)

	status, data := lockRequest(t, "GET", base+"/settings/app-lock", token, nil)
	if status != 200 || data["enabled"] != false || data["available"] != true {
		t.Fatalf("預設設定 status=%d data=%v", status, data)
	}
	settings := map[string]any{"enabled": true, "idleMinutes": 5, "lockOnHide": "telegram"}
	if status, _ = lockRequest(t, "PUT", base+"/settings/app-lock", token, settings); status != 400 {
		t.Fatalf("沒附密碼也能改設定 status=%d", status)
	}
	settings["password"] = "wrong"
	if status, _ = lockRequest(t, "PUT", base+"/settings/app-lock", token, settings); status != 403 {
		t.Fatalf("密碼錯也能改設定 status=%d", status)
	}
	settings["password"] = lockPassword
	settings["idleMinutes"] = 7
	if status, _ = lockRequest(t, "PUT", base+"/settings/app-lock", token, settings); status != 400 {
		t.Fatalf("不合法的閒置分鐘也收 status=%d", status)
	}
	enableAppLock(t, base, token)
	if got := sessionsStatus(t, base+"/sessions?token="+token); got != 200 {
		t.Fatalf("剛開啟就被鎖 status=%d", got)
	}

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+"/events?token="+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if status, _ = lockRequest(t, "POST", base+"/auth/lock", token, nil); status != 200 {
		t.Fatalf("上鎖 status=%d", status)
	}
	waitSecuritySocketClosed(t, conn)

	status, data = lockRequest(t, "GET", base+"/sessions", token, nil)
	if status != 423 || data["code"] != "app_locked" {
		t.Fatalf("鎖住後仍能讀 status=%d data=%v", status, data)
	}
	if _, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+"/events?token="+token, nil); err == nil {
		t.Fatal("鎖住後仍能開 WebSocket")
	}
	status, data = lockRequest(t, "GET", base+"/auth/lock-status", token, nil)
	if status != 200 || data["locked"] != true {
		t.Fatalf("鎖定狀態 status=%d data=%v", status, data)
	}
	status, data = lockRequest(t, "POST", base+"/auth/unlock", token, map[string]string{"password": "wrong"})
	if status != 403 || data["remaining"] != float64(4) {
		t.Fatalf("錯誤密碼 status=%d data=%v", status, data)
	}
	if status, _ = lockRequest(t, "POST", base+"/auth/unlock", token, map[string]string{"password": lockPassword}); status != 200 {
		t.Fatalf("解鎖 status=%d", status)
	}
	if got := sessionsStatus(t, base+"/sessions?token="+token); got != 200 {
		t.Fatalf("解鎖後仍被擋 status=%d", got)
	}

	// 全部鎖定：另一個網頁登入也一起鎖住。
	other := loginForSecurityTest(t, base)
	if status, _ = lockRequest(t, "POST", base+"/auth/lock-all", token, nil); status != 200 {
		t.Fatalf("全部鎖定 status=%d", status)
	}
	for _, tok := range []string{token, other} {
		if got := sessionsStatus(t, base+"/sessions?token="+tok); got != 423 {
			t.Fatalf("全部鎖定後仍能讀 status=%d", got)
		}
	}
	// 網頁重新登入從沒鎖開始（剛輸過密碼）。
	fresh := loginForSecurityTest(t, base)
	if got := sessionsStatus(t, base+"/sessions?token="+fresh); got != 200 {
		t.Fatalf("重新登入後被鎖 status=%d", got)
	}
}

func TestAppLockFailuresBlockAndRevokeWebLogin(t *testing.T) {
	base := startTestServer(t, "web:\n  password: "+lockPassword+"\n")
	token := loginForSecurityTest(t, base)
	enableAppLock(t, base, token)
	lockRequest(t, "POST", base+"/auth/lock", token, nil)
	for i := 1; i < appLockMaxFailures; i++ {
		status, data := lockRequest(t, "POST", base+"/auth/unlock", token, map[string]string{"password": "wrong"})
		if status != 403 || data["remaining"] != float64(appLockMaxFailures-i) {
			t.Fatalf("第 %d 次錯誤 status=%d data=%v", i, status, data)
		}
	}
	status, data := lockRequest(t, "POST", base+"/auth/unlock", token, map[string]string{"password": "wrong"})
	if status != 429 || data["code"] != "app_lock_blocked" {
		t.Fatalf("第 %d 次錯誤應暫停 status=%d data=%v", appLockMaxFailures, status, data)
	}
	if got := sessionsStatus(t, base+"/sessions?token="+token); got != 401 {
		t.Fatalf("連續錯誤後網頁登入應撤銷 status=%d", got)
	}
	// 同一 IP 的登入也被同一份錯誤計數擋下，不能換入口重新猜。
	status, _ = lockRequest(t, "POST", base+"/auth/login", "", map[string]string{"password": lockPassword})
	if status != 429 {
		t.Fatalf("解鎖錯誤沒算進登入限流 status=%d", status)
	}
}

func telegramLogin(t *testing.T, base, initData string) (string, bool) {
	t.Helper()
	req, _ := http.NewRequest("POST", base+"/auth/telegram", nil)
	req.Header.Set("X-Telegram-Init-Data", initData)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Token  string
		Locked bool
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Token == "" {
		t.Fatalf("telegram 登入 status=%d err=%v", resp.StatusCode, err)
	}
	return out.Token, out.Locked
}

func TestAppLockTelegramReopenStartsLocked(t *testing.T) {
	base := startTestServer(t, "bot_token: bot-secret\nwhitelist_tg_ids: [123]\nweb:\n  password: "+lockPassword+"\n")
	raw := signInitData("bot-secret", `{"id":123}`, time.Now())
	first, locked := telegramLogin(t, base, raw)
	if locked {
		t.Fatal("沒開鎖定時不該鎖")
	}
	enableAppLock(t, base, first)
	if got := sessionsStatusHeader(t, base, raw); got != 423 {
		t.Fatalf("開啟鎖定後直接帶 initData 應擋下 status=%d", got)
	}

	reopened, locked := telegramLogin(t, base, raw)
	if !locked {
		t.Fatal("寬限期外重開 Mini App 應從鎖住開始")
	}
	if got := sessionsStatus(t, base+"/sessions?token="+reopened); got != 423 {
		t.Fatalf("重開後沒鎖 status=%d", got)
	}
	if status, _ := lockRequest(t, "POST", base+"/auth/unlock", reopened, map[string]string{"password": lockPassword}); status != 200 {
		t.Fatalf("Mini App 解鎖 status=%d", status)
	}
	if got := sessionsStatus(t, base+"/sessions?token="+reopened); got != 200 {
		t.Fatalf("解鎖後仍被擋 status=%d", got)
	}
	if _, locked = telegramLogin(t, base, raw); locked {
		t.Fatal("剛解鎖一分鐘內重開不該再鎖")
	}
}

func TestAppLockNeedsWebPassword(t *testing.T) {
	base := startTestServer(t, "bot_token: bot-secret\nwhitelist_tg_ids: [123]\n")
	token, _ := telegramLogin(t, base, signInitData("bot-secret", `{"id":123}`, time.Now()))
	status, data := lockRequest(t, "GET", base+"/settings/app-lock", token, nil)
	if status != 200 || data["available"] != false {
		t.Fatalf("沒有 web 密碼應不可用 status=%d data=%v", status, data)
	}
	status, data = lockRequest(t, "PUT", base+"/settings/app-lock", token, map[string]any{"enabled": true, "idleMinutes": 5, "lockOnHide": "telegram", "password": "x"})
	if status != 400 || data["code"] != "app_lock_unavailable" {
		t.Fatalf("沒有 web 密碼也能開啟 status=%d data=%v", status, data)
	}
}
