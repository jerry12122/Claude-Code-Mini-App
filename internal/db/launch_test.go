package db

import (
	"testing"
)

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
