package ws

import (
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
)

// startSecretWakeTurn 起一個 fakeq 會話、送出 prompt，並等到後端登記任務。
// 回傳的 send 用來送卡片操作；喚醒走真的 Dispatch，所以會變成會話裡的一則使用者訊息。
func startSecretWakeTurn(t *testing.T, prompt string) (sessionID string, send func(map[string]any), users func() []string) {
	t.Helper()
	real := secretWake
	freshSecrets(t)
	secretWake = real
	secrets.notify = func(sid string, m serverMsg) { hub.Broadcast(sid, m) }

	db, wsURL := startTestServer(t)
	s, err := db.CreateSession("wake", "", t.TempDir(), "default", "fakeq", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(s.ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	if err := conn.WriteJSON(map[string]string{"type": "input", "data": prompt}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "任務登記", func() bool { return taskIsActive(s.ID) })
	return s.ID, func(m map[string]any) {
		if err := conn.WriteJSON(m); err != nil {
			t.Fatal(err)
		}
	}, func() []string { return userMessages(db, s.ID) }
}

func wakeCount(msgs []string, needle string) int {
	n := 0
	for _, m := range msgs {
		if strings.Contains(m, needle) {
			n++
		}
	}
	return n
}

// 回報：agent 回 approval_pending 後還在寫回覆（或程序在 result 後仍活著、畫面已是閒置）時就按核准，
// 核准的系統通知從來沒送出，agent 收尾後就停在那裡。現在要等這一輪收尾再送。
func TestSecretWake_DecisionDuringTurnIsDeliveredAfterTurn(t *testing.T) {
	for _, prompt := range []string{"block-wake", "linger-wake"} {
		t.Run(prompt, func(t *testing.T) {
			sid, send, msgs := startSecretWakeTurn(t, prompt)
			ap := RequestCommandApproval(sid, CommandSpec{SecretID: "tok", Executable: "python", Injection: "stdin"}, "")
			send(map[string]any{"type": "command_approval_decision", "approval_id": ap.ApprovalID, "allow": true})
			waitFor(t, "核准定案", func() bool { return len(PendingCommandApprovals(sid)) == 0 })
			time.Sleep(100 * time.Millisecond)
			if got := wakeCount(msgs(), ap.ApprovalID); got != 0 {
				t.Fatalf("這一輪還沒結束，不應插入喚醒訊息: %d", got)
			}

			fakeGate <- nil
			waitFor(t, "收尾後送出核准通知", func() bool { return wakeCount(msgs(), ap.ApprovalID) == 1 })
			waitFor(t, "喚醒回合結束", func() bool { return !taskIsActive(sid) })
			if got := wakeCount(msgs(), ap.ApprovalID); got != 1 {
				t.Fatalf("核准通知應只送一次: %d", got)
			}
		})
	}
}

// agent 在同一輪裡自己輪詢、已經用掉核准，收尾後就不必再叫它一次。
func TestSecretWake_SkippedWhenAgentAlreadyUsedApproval(t *testing.T) {
	sid, send, msgs := startSecretWakeTurn(t, "block-used")
	spec := CommandSpec{SecretID: "tok", Executable: "python", Injection: "stdin"}
	ap := RequestCommandApproval(sid, spec, "")
	send(map[string]any{"type": "command_approval_decision", "approval_id": ap.ApprovalID, "allow": true})
	waitFor(t, "核准定案", func() bool { return len(PendingCommandApprovals(sid)) == 0 })
	if got := RequestCommandApproval(sid, spec, ap.ApprovalID); got.Status != "approved" {
		t.Fatalf("agent 帶 approval_id 重呼叫應放行: %+v", got)
	}

	fakeGate <- nil
	waitFor(t, "回合結束", func() bool { return !taskIsActive(sid) })
	time.Sleep(150 * time.Millisecond)
	if got := wakeCount(msgs(), ap.ApprovalID); got != 0 {
		t.Fatalf("核准已用掉，不應再喚醒: %d", got)
	}
}

// 密碼輸入卡同理：這一輪還在跑時提交，收尾後要通知 agent 密文已就緒。
func TestSecretWake_SubmitDuringTurnIsDeliveredAfterTurn(t *testing.T) {
	sid, send, msgs := startSecretWakeTurn(t, "block-submit")
	res, err := RequestSecret(sid, sid, "tok-submit", "d", 300)
	if err != nil {
		t.Fatal(err)
	}
	var pub string
	for _, p := range PendingSecretPrompts(sid) {
		pub = p.ServerPublicKey
	}
	send(submitMap(res.PromptID, encryptFor(t, pub, "plain-secret-value")))
	waitFor(t, "密文存入", func() bool { _, ok := secrets.vault.Info("tok-submit"); return ok })

	fakeGate <- nil
	waitFor(t, "收尾後送出密文通知", func() bool { return wakeCount(msgs(), `"tok-submit"`) == 1 })
	for _, m := range msgs() {
		if strings.Contains(m, "plain-secret-value") {
			t.Fatalf("喚醒訊息含密文: %q", m)
		}
	}
	waitFor(t, "喚醒回合結束", func() bool { return !taskIsActive(sid) })
}
