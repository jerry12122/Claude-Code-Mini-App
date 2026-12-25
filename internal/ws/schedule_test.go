package ws

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
)

func idleSnap() quota.Snapshot {
	return snapWith(false, quota.Window{Key: "session", Label: "5h", Percent: pct(10)})
}

func TestScheduledRunSkipsWithoutQueueing(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(t *testing.T, h *guardHarness)
		reason string
		queued int
	}{
		{"執行中", func(t *testing.T, h *guardHarness) { _ = h.db.UpdateSessionStatus(h.id, db.SessionStatusRunning) }, "忙碌", 0},
		{"等待授權", func(t *testing.T, h *guardHarness) {
			_ = h.db.UpdateSessionStatus(h.id, db.SessionStatusAwaitingConfirm)
		}, "忙碌", 0},
		{"等額度恢復", func(t *testing.T, h *guardHarness) {
			if _, err := h.db.Exec(`UPDATE sessions SET quota_resume_state = ? WHERE id = ?`, db.QuotaResumeWaiting, h.id); err != nil {
				t.Fatal(err)
			}
		}, "額度恢復", 0},
		{"佇列非空", func(t *testing.T, h *guardHarness) { h.enqueue(t, "先來的") }, "佇列", 1},
		{"額度守門", func(t *testing.T, h *guardHarness) {
			h.snap = snapWith(false, quota.Window{Key: "session", Label: "5h", Percent: pct(95)})
		}, "95", 0},
		{"桌面更新中", func(t *testing.T, h *guardHarness) {
			setGateDB(h.db)
			done, err := TryBeginDesktopUpdate()
			if err != nil {
				t.Skipf("閘門忙碌：%v", err)
			}
			t.Cleanup(done)
		}, "更新", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newGuardHarness(t, idleSnap(), 90)
			c.setup(t, h)
			reason, err := h.d.runScheduled("定時指令", false)
			if err != nil || !strings.Contains(reason, c.reason) {
				t.Fatalf("reason=%q err=%v", reason, err)
			}
			if h.starts != 0 || queueLen(h.db, h.id) != c.queued {
				t.Fatalf("starts=%d queue=%d", h.starts, queueLen(h.db, h.id))
			}
			if paused, _ := h.db.QueuePaused(h.id); paused {
				t.Fatal("跳過不可暫停佇列")
			}
		})
	}
}

func TestScheduledRunFreshContextKeepsHistory(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		h := newGuardHarness(t, idleSnap(), 90)
		if err := h.db.UpdateAgentSessionID(h.id, "old-id"); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.AddUserMessageWithAttachments(h.id, "之前的", "", nil); err != nil {
			t.Fatal(err)
		}
		if reason, err := h.d.runScheduled("定時指令", fresh); err != nil || reason != "" || h.starts != 1 {
			t.Fatalf("reason=%q err=%v starts=%d", reason, err, h.starts)
		}
		s, err := h.db.GetSession(h.id)
		if err != nil || (s.AgentSessionID == "") != fresh {
			t.Fatalf("fresh=%v agent_session_id=%q", fresh, s.AgentSessionID)
		}
		if msgs, err := h.db.ListMessages(h.id); err != nil || len(msgs) != 1 {
			t.Fatalf("紀錄要保留 msgs=%d err=%v", len(msgs), err)
		}
	}
}

// 只有喚醒連線能觸發；default 模式遇到拒絕時停在等待授權，不自動放行。
func TestScheduleRunMessage(t *testing.T) {
	database, url := startQuotaRefreshServer(t, nil)
	s := quotaSession(t, database, "排程", "claude")

	owner := dialQuota(t, url(s.ID))
	defer owner.Close()
	if err := owner.WriteJSON(map[string]any{"type": "schedule_run", "data": "不該執行"}); err != nil {
		t.Fatal(err)
	}

	wake := dialWake(t, url(s.ID))
	defer wake.Close()
	if err := wake.WriteJSON(map[string]any{"type": "schedule_run", "data": "needperm 定時指令"}); err != nil {
		t.Fatal(err)
	}
	_ = wake.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		var m serverMsg
		if err := wake.ReadJSON(&m); err != nil {
			t.Fatalf("沒收到 schedule_ran：%v", err)
		}
		if m.Type == "schedule_ran" {
			if m.Started == nil || !*m.Started {
				t.Fatalf("ack=%+v", m)
			}
			break
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := database.GetSession(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == db.SessionStatusAwaitingConfirm {
			if got.PermissionMode != "default" {
				t.Fatalf("permission_mode=%s", got.PermissionMode)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("status=%s", got.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if strings.Contains(m.Content, "不該執行") {
			t.Fatal("一般連線不可觸發排程執行")
		}
	}
}

func dialWake(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(url, http.Header{"X-Miniapp-Room-Wake": []string{"test"}})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

// 重新開始的 agent 沒看過任何東西：「只在第一則送出」的全域指令要能再送一次。
func TestScheduledFreshRunResendsGlobalInstruction(t *testing.T) {
	h := newGuardHarness(t, idleSnap(), 90)
	m, err := h.db.AddUserMessageWithAttachments(h.id, "之前的", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.MarkGlobalInstructionSent(h.id, m.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ fresh, sent bool }{{false, true}, {true, false}} {
		if _, err := h.d.runScheduled("定時指令", step.fresh); err != nil {
			t.Fatal(err)
		}
		if sent, err := h.db.GlobalInstructionSent(h.id); err != nil || sent != step.sent {
			t.Fatalf("fresh=%v sent=%v err=%v", step.fresh, sent, err)
		}
	}
}

// MCP 喚醒的排程連線沒有 tg_id：等授權的通知要退回白名單唯一使用者。
func TestScheduledPermissionNotifiesSoleUser(t *testing.T) {
	h := newGuardHarness(t, idleSnap(), 90)
	if _, err := h.db.Exec(`INSERT INTO users (tg_id) VALUES (42)`); err != nil {
		t.Fatal(err)
	}
	if got := (&wsConn{database: h.db}).confirmNotifyID(); got != 42 {
		t.Fatalf("notify id=%d", got)
	}
}
