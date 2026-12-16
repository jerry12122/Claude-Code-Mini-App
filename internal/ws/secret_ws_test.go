package ws

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// syncBuf 讓測試安全地收集 slog 輸出。
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newSecretWSSession(t *testing.T) (*db.DB, func(string, string) string, *db.Session) {
	t.Helper()
	database, dial := startShareServer(t)
	s, err := database.CreateSession("secret", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	return database, dial, s
}

func submitMap(promptID string, sub secretSubmission) map[string]any {
	return map[string]any{
		"type": "secret_submit", "prompt_id": promptID,
		"client_public_key": sub.ClientPublicKey, "nonce": sub.Nonce, "ciphertext": sub.Ciphertext,
		"ttl_seconds": sub.TTLSeconds, "single_use": sub.SingleUse,
	}
}

func rowCounts(t *testing.T, database *db.DB, sessionID string) (int, int) {
	t.Helper()
	msgs, err := database.ListMessages(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	q, err := database.CountQueuedMessages(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return len(msgs), q
}

func TestSecretWS_OwnerSubmitKeepsDBAndLogsClean(t *testing.T) {
	// 先換密文狀態再起伺服器：Cleanup 後進先出，伺服器連線收掉之後才還原全域。
	freshSecrets(t)
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }
	database, dial, s := newSecretWSSession(t)

	logs := &syncBuf{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "sync", isType("sync"))
	msgsBefore, queueBefore := rowCounts(t, database, s.ID)

	res, err := RequestSecret(s.ID, s.ID, "tok", "GitHub token", 300)
	if err != nil || res.Status != "pending" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	prompt := owner.await(t, "secret_prompt", isType("secret_prompt"))
	sp, _ := prompt["secret_prompt"].(map[string]any)
	pub, _ := sp["server_public_key"].(string)
	if sp["prompt_id"] != res.PromptID || pub == "" || sp["description"] != "GitHub token" {
		t.Fatalf("secret_prompt=%v", sp)
	}

	const plain = "hunter2-unique-plaintext"
	sub := encryptFor(t, pub, plain)
	owner.send(t, submitMap(res.PromptID, sub))
	done := owner.await(t, "secret_prompt_done", isType("secret_prompt_done"))
	if dp, _ := done["secret_prompt"].(map[string]any); dp["status"] != "stored" {
		t.Fatalf("done=%v", done)
	}
	if info, ok := SecretVault().Info("tok"); !ok || info.TTLSeconds != 300 {
		t.Fatalf("info=%+v ok=%v", info, ok)
	}

	if m, q := rowCounts(t, database, s.ID); m != msgsBefore || q != queueBefore {
		t.Fatalf("資料表筆數改變: messages %d->%d queued %d->%d", msgsBefore, m, queueBefore, q)
	}
	owner.barrier(t)
	for _, needle := range []string{plain, sub.Ciphertext, sub.Nonce, sub.ClientPublicKey} {
		if strings.Contains(logs.String(), needle) {
			t.Fatalf("日誌含有密文或其傳輸內容 %q:\n%s", needle, logs.String())
		}
	}
}

func TestSecretWS_GuestsNeverSeePromptOrSubmit(t *testing.T) {
	// 先換密文狀態再起伺服器：Cleanup 後進先出，伺服器連線收掉之後才還原全域。
	freshSecrets(t)
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }
	database, dial, s := newSecretWSSession(t)

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "owner sync", isType("sync"))
	_, ed := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯者", time.Hour)
	editor := dialClient(t, dial(s.ID, ed.Guest.Token))
	editor.await(t, "editor sync", isType("sync"))
	_, vw := newShare(t, database, s.ID, db.ShareRoleViewer, db.ShareModeLive, "觀眾", time.Hour)
	viewer := dialClient(t, dial(s.ID, vw.Guest.Token))
	viewer.await(t, "viewer sync", isType("sync"))

	res, _ := RequestSecret(s.ID, s.ID, "tok", "", 300)
	prompt := owner.await(t, "secret_prompt", isType("secret_prompt"))
	pub := prompt["secret_prompt"].(map[string]any)["server_public_key"].(string)

	for name, g := range map[string]*wsClient{"editor": editor, "viewer": viewer} {
		g.send(t, submitMap(res.PromptID, encryptFor(t, pub, "stolen")))
		g.send(t, map[string]any{"type": "secret_cancel", "prompt_id": res.PromptID})
		g.barrier(t)
		if n := g.count(isType("secret_prompt")) + g.count(isType("secret_prompt_done")); n != 0 {
			t.Fatalf("%s 不應收到任何密文提示訊息，收到 %d", name, n)
		}
	}
	if _, ok := SecretVault().Info("tok"); ok {
		t.Fatal("訪客提交不應存入密文")
	}
	if got, _ := RequestSecret(s.ID, s.ID, "tok", "", 300); got.Status != "pending" || got.PromptID != res.PromptID {
		t.Fatalf("訪客取消不應影響提示: %+v", got)
	}
}

func TestSecretWS_ReconnectShowsPendingPrompt(t *testing.T) {
	// 先換密文狀態再起伺服器：Cleanup 後進先出，伺服器連線收掉之後才還原全域。
	freshSecrets(t)
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }
	_, dial, s := newSecretWSSession(t)

	res, _ := RequestSecret(s.ID, s.ID, "tok", "desc", 300)
	for i := 0; i < 2; i++ { // 第二次模擬斷線重連
		c := dialClient(t, dial(s.ID, ""))
		p := c.await(t, "重連後補送 secret_prompt", isType("secret_prompt"))
		if sp := p["secret_prompt"].(map[string]any); sp["prompt_id"] != res.PromptID {
			t.Fatalf("prompt=%v", sp)
		}
		c.conn.Close()
		<-c.closed
	}
}

func TestSecretWS_OwnerCancelAndBadSubmitReportError(t *testing.T) {
	// 先換密文狀態再起伺服器：Cleanup 後進先出，伺服器連線收掉之後才還原全域。
	freshSecrets(t)
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }
	_, dial, s := newSecretWSSession(t)

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "sync", isType("sync"))
	res, _ := RequestSecret(s.ID, s.ID, "tok", "", 300)
	prompt := owner.await(t, "secret_prompt", isType("secret_prompt"))
	pub := prompt["secret_prompt"].(map[string]any)["server_public_key"].(string)

	bad := encryptFor(t, pub, "x")
	bad.Ciphertext = "AAAA"
	owner.send(t, submitMap(res.PromptID, bad))
	e := owner.await(t, "secret_error", isType("secret_error"))
	if strings.Contains(e["content"].(string), "AAAA") {
		t.Fatalf("錯誤訊息不應回顯提交內容: %v", e)
	}

	// ttl 是非整數時整則 JSON 解析失敗，也要回錯誤而不是靜默吞掉。
	owner.send(t, map[string]any{"type": "secret_submit", "prompt_id": res.PromptID, "ttl_seconds": 1.5})
	waitFor(t, "第二個 secret_error", func() bool { return owner.count(isType("secret_error")) >= 2 })

	owner.send(t, map[string]any{"type": "secret_cancel", "prompt_id": res.PromptID})
	done := owner.await(t, "done", isType("secret_prompt_done"))
	if dp := done["secret_prompt"].(map[string]any); dp["status"] != "cancelled" {
		t.Fatalf("done=%v", done)
	}
}

func TestSecretWS_ApprovalOwnerOnly(t *testing.T) {
	// 先換密文狀態再起伺服器：Cleanup 後進先出，伺服器連線收掉之後才還原全域。
	freshSecrets(t)
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }
	database, dial, s := newSecretWSSession(t)

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "owner sync", isType("sync"))
	_, ed := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯者", time.Hour)
	editor := dialClient(t, dial(s.ID, ed.Guest.Token))
	editor.await(t, "editor sync", isType("sync"))

	res := RequestCommandApproval(s.ID, cmdSpec(), "")
	owner.await(t, "command_approval", isType("command_approval"))

	editor.send(t, map[string]any{"type": "command_approval_decision", "approval_id": res.ApprovalID, "allow": true})
	editor.barrier(t)
	if editor.count(isType("command_approval")) != 0 || editor.count(isType("command_approval_done")) != 0 {
		t.Fatal("訪客不應收到核准卡")
	}
	if got := RequestCommandApproval(s.ID, cmdSpec(), res.ApprovalID); got.Status != "approval_pending" {
		t.Fatalf("訪客的核准不應生效: %+v", got)
	}

	owner.send(t, map[string]any{"type": "command_approval_decision", "approval_id": res.ApprovalID, "allow": true})
	owner.await(t, "command_approval_done", isType("command_approval_done"))
	if got := RequestCommandApproval(s.ID, cmdSpec(), res.ApprovalID); got.Status != "approved" {
		t.Fatalf("擁有者核准應生效: %+v", got)
	}
}

// 使用者在卡片上操作完，要自動喚醒 agent：訊息帶 secret_id／approval_id，但不含密文。
func TestSecretWS_ActionsWakeAgent(t *testing.T) {
	// 先換密文狀態再起伺服器：Cleanup 後進先出，伺服器連線收掉之後才還原全域。
	freshSecrets(t)
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }
	var wokeMu sync.Mutex
	var woke []string
	secretWake = func(_ *wsConn, text string) { wokeMu.Lock(); woke = append(woke, text); wokeMu.Unlock() }
	_, dial, s := newSecretWSSession(t)

	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "sync", isType("sync"))

	res, _ := RequestSecret(s.ID, s.ID, "tok", "d", 300)
	prompt := owner.await(t, "secret_prompt", isType("secret_prompt"))
	pub, _ := prompt["secret_prompt"].(map[string]any)["server_public_key"].(string)
	const plain = "wake-plaintext-unique"
	owner.send(t, submitMap(res.PromptID, encryptFor(t, pub, plain)))
	owner.await(t, "done", isType("secret_prompt_done"))

	spec := CommandSpec{SecretID: "tok", Executable: "python", Injection: "stdin"}
	ap := RequestCommandApproval(s.ID, spec, "")
	owner.await(t, "approval", isType("command_approval"))
	owner.send(t, map[string]any{"type": "command_approval_decision", "approval_id": ap.ApprovalID, "allow": true})
	owner.await(t, "approval done", isType("command_approval_done"))
	owner.barrier(t)

	wokeMu.Lock()
	defer wokeMu.Unlock()
	if len(woke) != 2 || !strings.Contains(woke[0], `"tok"`) || !strings.Contains(woke[1], ap.ApprovalID) {
		t.Fatalf("喚醒訊息不符: %q", woke)
	}
	for _, w := range woke {
		if strings.Contains(w, plain) {
			t.Fatalf("喚醒訊息含密文: %q", w)
		}
	}
}
