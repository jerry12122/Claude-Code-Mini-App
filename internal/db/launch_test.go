package db

import (
	"context"
	"errors"
	"testing"
)

func TestChangeIdleLaunch(t *testing.T) {
	d := roomTestDB(t)
	s, err := d.CreateSessionRecord(Session{Name: "x", AgentType: "claude", WorkDir: "/a", AgentProfile: "personal"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateAgentSessionID(s.ID, "sid-1"); err != nil {
		t.Fatal(err)
	}
	s, _ = d.GetSession(s.ID)
	if err := d.ChangeIdleLaunch(context.Background(), s, "work", "/b", "", true); err != nil {
		t.Fatal(err)
	}
	got, _ := d.GetSession(s.ID)
	if got.AgentProfile != "work" || got.WorkDir != "/b" || got.AgentSessionID != "" || !got.LaunchHandoff {
		t.Fatalf("got %+v", got)
	}
	// 舊的快照再切一次要失敗（別人已經改過）
	if err := d.ChangeIdleLaunch(context.Background(), s, "personal", "/a", "sid-1", false); !errors.Is(err, ErrLaunchBusy) {
		t.Fatalf("過期快照應拒絕：%v", err)
	}
	// 新一輪拿到 CLI id 後清掉摘錄旗標
	if err := d.UpdateAgentSessionID(s.ID, "sid-2"); err != nil {
		t.Fatal(err)
	}
	if got, _ = d.GetSession(s.ID); got.LaunchHandoff {
		t.Fatal("拿到新的 CLI 對話後應清掉 launch_handoff")
	}
	if err := d.UpdateSessionStatus(s.ID, SessionStatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := d.ChangeIdleLaunch(context.Background(), got, "personal", "/a", "sid-2", false); !errors.Is(err, ErrLaunchBusy) {
		t.Fatalf("執行中不能切：%v", err)
	}
}

func TestRecentConversation(t *testing.T) {
	d := roomTestDB(t)
	s, _ := d.CreateSessionRecord(Session{Name: "x", AgentType: "claude"})
	for _, m := range []struct{ role, text string }{{"user", "q1"}, {"claude", "a1"}, {"system", "note"}, {"user", "q2"}, {"claude", "a2"}} {
		if err := d.AddMessage(s.ID, m.role, m.text, ""); err != nil {
			t.Fatal(err)
		}
	}
	got, err := d.RecentConversation(s.ID, 3)
	if err != nil || len(got) != 3 || got[0].Content != "a1" || got[2].Content != "a2" {
		t.Fatalf("got %d err=%v", len(got), err)
	}
}
