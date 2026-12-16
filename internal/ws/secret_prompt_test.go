package ws

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/box"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/vault"
)

// secretNotes 收集 secrets 狀態送出的 server→client 訊息，不經真正的 hub。
type secretNotes struct {
	mu   sync.Mutex
	msgs []serverMsg
	sess []string
}

func (n *secretNotes) add(sessionID string, m serverMsg) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.msgs = append(n.msgs, m)
	n.sess = append(n.sess, sessionID)
}

func (n *secretNotes) ofType(t string) []serverMsg {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []serverMsg
	for _, m := range n.msgs {
		if m.Type == t {
			out = append(out, m)
		}
	}
	return out
}

// freshSecrets 換上全新的密文狀態並攔截通知；測試結束還原。
func freshSecrets(t *testing.T) *secretNotes {
	t.Helper()
	old := secrets
	notes := &secretNotes{}
	secrets = newSecretState()
	secrets.notify = notes.add
	oldWake := secretWake
	secretWake = func(*wsConn, string) {}
	t.Cleanup(func() { secrets, secretWake = old, oldWake })
	return notes
}

// encryptFor 模擬前端：用一次性金鑰對把 plain 加密給 serverPub（base64）。
func encryptFor(t *testing.T, serverPubB64, plain string) secretSubmission {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(serverPubB64)
	if err != nil || len(raw) != 32 {
		t.Fatalf("server_public_key 無效: %v len=%d", err, len(raw))
	}
	var srv [32]byte
	copy(srv[:], raw)
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	ct := box.Seal(nil, []byte(plain), &nonce, &srv, priv)
	return secretSubmission{
		ClientPublicKey: base64.StdEncoding.EncodeToString(pub[:]),
		Nonce:           base64.StdEncoding.EncodeToString(nonce[:]),
		Ciphertext:      base64.StdEncoding.EncodeToString(ct),
		TTLSeconds:      300,
	}
}

func startPrompt(t *testing.T, notes *secretNotes) (string, string) {
	t.Helper()
	res, err := RequestSecret("S1", "S1", "tok", "GitHub token", 300)
	if err != nil || res.Status != "pending" || res.PromptID == "" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	ps := notes.ofType("secret_prompt")
	if len(ps) != 1 || ps[0].SecretPrompt.PromptID != res.PromptID {
		t.Fatalf("應送出一則 secret_prompt: %+v", ps)
	}
	return res.PromptID, ps[0].SecretPrompt.ServerPublicKey
}

func TestSecretPromptRoundTrip(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)

	sub := encryptFor(t, pub, "hunter2")
	if err := SubmitSecret("S1", pid, sub); err != nil {
		t.Fatal(err)
	}
	info, ok := SecretVault().Info("tok")
	if !ok || info.TTLSeconds != 300 || info.MaxUses != 0 {
		t.Fatalf("info=%+v ok=%v", info, ok)
	}
	var got string
	_ = SecretVault().Use("tok", func(s []byte) error { got = string(s); return nil })
	if got != "hunter2" {
		t.Fatalf("解密結果 %q", got)
	}
	res, _ := RequestSecret("S1", "S1", "tok", "", 300)
	if res.Status != "stored" || res.PromptID != "" || res.RemainingSeconds <= 0 {
		t.Fatalf("已有密文應回 stored: %+v", res)
	}
	done := notes.ofType("secret_prompt_done")
	if len(done) != 1 || done[0].SecretPrompt.Status != "stored" || done[0].SecretPrompt.PromptID != pid {
		t.Fatalf("done=%+v", done)
	}
}

func TestSecretSingleUseFlag(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)
	sub := encryptFor(t, pub, "hunter2")
	sub.SingleUse = true
	if err := SubmitSecret("S1", pid, sub); err != nil {
		t.Fatal(err)
	}
	if info, _ := SecretVault().Info("tok"); info.MaxUses != 1 {
		t.Fatalf("single_use 應轉成 max_uses=1: %+v", info)
	}
}

func TestSecretPollDoesNotRecreateCard(t *testing.T) {
	notes := freshSecrets(t)
	pid, _ := startPrompt(t, notes)
	for i := 0; i < 3; i++ {
		res, err := RequestSecret("S1", "S1", "tok", "", 300)
		if err != nil || res.Status != "pending" || res.PromptID != pid {
			t.Fatalf("輪詢應回同一個提示: %+v err=%v", res, err)
		}
	}
	if n := len(notes.ofType("secret_prompt")); n != 1 {
		t.Fatalf("輪詢不應重複建卡，卡片數 %d", n)
	}
}

func TestSecretTamperedCiphertextKeepsPromptPending(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)

	sub := encryptFor(t, pub, "hunter2")
	ct, _ := base64.StdEncoding.DecodeString(sub.Ciphertext)
	ct[len(ct)-1] ^= 0xff
	sub.Ciphertext = base64.StdEncoding.EncodeToString(ct)
	if err := SubmitSecret("S1", pid, sub); err == nil {
		t.Fatal("竄改的密文應被拒絕")
	}
	if _, ok := SecretVault().Info("tok"); ok {
		t.Fatal("拒絕後不應存入任何東西")
	}
	if res, _ := RequestSecret("S1", "S1", "tok", "", 300); res.Status != "pending" || res.PromptID != pid {
		t.Fatalf("解密失敗後提示應維持待處理: %+v", res)
	}
	// 之後用正確密文仍可提交。
	if err := SubmitSecret("S1", pid, encryptFor(t, pub, "hunter2")); err != nil {
		t.Fatalf("重新提交失敗: %v", err)
	}
}

func TestSecretSecondSubmissionRejectedAndValueKept(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)
	if err := SubmitSecret("S1", pid, encryptFor(t, pub, "first")); err != nil {
		t.Fatal(err)
	}
	if err := SubmitSecret("S1", pid, encryptFor(t, pub, "second")); err == nil {
		t.Fatal("第二次提交應被拒絕")
	}
	var got string
	_ = SecretVault().Use("tok", func(s []byte) error { got = string(s); return nil })
	if got != "first" {
		t.Fatalf("已存密文不應被改動: %q", got)
	}
}

func TestSecretPrivateKeyDiscardedAfterSubmit(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)
	p := secrets.prompts[pid]
	if err := SubmitSecret("S1", pid, encryptFor(t, pub, "hunter2")); err != nil {
		t.Fatal(err)
	}
	if *p.priv != [32]byte{} {
		t.Fatal("提交成功後私鑰應清零")
	}
}

func TestSecretUnknownAndWrongSessionRejected(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)
	sub := encryptFor(t, pub, "hunter2")
	if err := SubmitSecret("S1", "no-such-prompt", sub); err == nil {
		t.Fatal("未知提示應被拒絕")
	}
	if err := SubmitSecret("OTHER", pid, sub); err == nil {
		t.Fatal("非該提示所屬 session 的提交應被拒絕")
	}
	if err := CancelSecretPrompt("OTHER", pid); err == nil {
		t.Fatal("非所屬 session 的取消應被拒絕")
	}
	if _, ok := SecretVault().Info("tok"); ok {
		t.Fatal("被拒絕的提交不應存入")
	}
}

func TestSecretMissingTTLRejectedPromptStaysPending(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)
	sub := encryptFor(t, pub, "hunter2")
	sub.TTLSeconds = 0
	if err := SubmitSecret("S1", pid, sub); err == nil {
		t.Fatal("缺少存活時間應被拒絕")
	}
	if res, _ := RequestSecret("S1", "S1", "tok", "", 300); res.Status != "pending" {
		t.Fatalf("提示應維持待處理: %+v", res)
	}
}

func TestSecretPromptExpires(t *testing.T) {
	notes := freshSecrets(t)
	old := secretPromptTimeout
	secretPromptTimeout = 40 * time.Millisecond
	t.Cleanup(func() { secretPromptTimeout = old })

	pid, pub := startPrompt(t, notes)
	// 逾時計時器會在另一條 goroutine 改 prompts，讀取要持鎖。
	secrets.mu.Lock()
	p := secrets.prompts[pid]
	secrets.mu.Unlock()
	time.Sleep(150 * time.Millisecond)

	if err := SubmitSecret("S1", pid, encryptFor(t, pub, "hunter2")); err == nil {
		t.Fatal("逾時後提交應被拒絕")
	}
	if *p.priv != [32]byte{} {
		t.Fatal("逾時後私鑰應清零")
	}
	res, _ := RequestSecret("S1", "S1", "tok", "", 300)
	if res.Status != "expired" {
		t.Fatalf("終態 expired 應回報一次: %+v", res)
	}
	if done := notes.ofType("secret_prompt_done"); len(done) != 1 || done[0].SecretPrompt.Status != "expired" {
		t.Fatalf("done=%+v", done)
	}
	// 終態只回報一次：下一次呼叫建立新提示。
	res, _ = RequestSecret("S1", "S1", "tok", "", 300)
	if res.Status != "pending" || res.PromptID == pid {
		t.Fatalf("下一次呼叫應建立新提示: %+v", res)
	}
}

func TestSecretCancelThenReprompt(t *testing.T) {
	notes := freshSecrets(t)
	pid, _ := startPrompt(t, notes)
	if err := CancelSecretPrompt("S1", pid); err != nil {
		t.Fatal(err)
	}
	if _, ok := SecretVault().Info("tok"); ok {
		t.Fatal("取消後不應有密文")
	}
	if res, _ := RequestSecret("S1", "S1", "tok", "", 300); res.Status != "cancelled" {
		t.Fatalf("取消終態應回報一次: %+v", res)
	}
	if res, _ := RequestSecret("S1", "S1", "tok", "", 300); res.Status != "pending" || res.PromptID == pid {
		t.Fatalf("取消回報後下一次應建立新提示: %+v", res)
	}
	if done := notes.ofType("secret_prompt_done"); len(done) != 1 || done[0].SecretPrompt.Status != "cancelled" {
		t.Fatalf("done=%+v", done)
	}
}

func TestSecretPendingPromptsForReconnect(t *testing.T) {
	notes := freshSecrets(t)
	pid, _ := startPrompt(t, notes)
	got := PendingSecretPrompts("S1")
	if len(got) != 1 || got[0].PromptID != pid || got[0].ServerPublicKey == "" || got[0].Description != "GitHub token" {
		t.Fatalf("got=%+v", got)
	}
	if len(PendingSecretPrompts("S2")) != 0 {
		t.Fatal("其他 session 不應看到此提示")
	}
	_ = CancelSecretPrompt("S1", pid)
	if len(PendingSecretPrompts("S1")) != 0 {
		t.Fatal("取消後不應再列出")
	}
}

func TestSecretRequestValidatesInput(t *testing.T) {
	freshSecrets(t)
	if _, err := RequestSecret("S1", "S1", "", "", 300); err == nil {
		t.Fatal("空 secret_id 應被拒絕")
	}
	if _, err := RequestSecret("S1", "S1", "tok", "", -1); err == nil {
		t.Fatal("無效的預設存活時間應被拒絕")
	}
}

// vault 套件的錯誤型別要能被 ws 辨識（避免把 ErrBadTTL 吞成通用錯誤）。
func TestSecretSubmitSurfacesVaultError(t *testing.T) {
	notes := freshSecrets(t)
	pid, pub := startPrompt(t, notes)
	sub := encryptFor(t, pub, "hunter2")
	sub.TTLSeconds = 99999999
	err := SubmitSecret("S1", pid, sub)
	if err == nil || !errors.Is(err, vault.ErrBadTTL) {
		t.Fatalf("err=%v", err)
	}
}

func TestSecretPendingPromptCap(t *testing.T) {
	notes := freshSecrets(t)
	for i := 0; i < maxPendingPrompts; i++ {
		if _, err := RequestSecret("S1", "S1", fmt.Sprintf("k%d", i), "", 300); err != nil {
			t.Fatalf("第 %d 個提示不該被擋: %v", i, err)
		}
	}
	if _, err := RequestSecret("S1", "S1", "one-too-many", "", 300); err == nil {
		t.Fatal("超過待處理上限應被拒絕")
	}
	if n := len(notes.ofType("secret_prompt")); n != maxPendingPrompts {
		t.Fatalf("被拒絕的請求不應建卡，卡片數 %d", n)
	}
	// 既有提示的輪詢不受上限影響；處理掉一個後又能建立。
	if res, err := RequestSecret("S1", "S1", "k0", "", 300); err != nil || res.Status != "pending" {
		t.Fatalf("輪詢既有提示不應被擋: %+v %v", res, err)
	}
	_ = CancelSecretPrompt("S1", secrets.bySecret["k1"].id)
	if _, err := RequestSecret("S1", "S1", "one-too-many", "", 300); err != nil {
		t.Fatalf("取消一個後應能再建立: %v", err)
	}
}

func TestSecretApprovalPendingCap(t *testing.T) {
	freshSecrets(t)
	for i := 0; i < maxPendingPrompts; i++ {
		c := cmdSpec()
		c.Args = []string{fmt.Sprint(i)}
		if got := RequestCommandApproval("S1", c, ""); got.Status != "approval_pending" {
			t.Fatalf("第 %d 個: %+v", i, got)
		}
	}
	c := cmdSpec()
	c.Args = []string{"overflow"}
	if got := RequestCommandApproval("S1", c, ""); got.Status != "busy" {
		t.Fatalf("超過上限應回 busy: %+v", got)
	}
}
