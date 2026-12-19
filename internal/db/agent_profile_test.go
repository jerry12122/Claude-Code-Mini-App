package db

import (
	"errors"
	"testing"
)

func TestAgentProfilesCRUD(t *testing.T) {
	d := roomTestDB(t)
	if err := d.SaveAgentProfile(AgentProfile{AgentType: "claude", Name: "work", Label: "公司", Env: map[string]string{"CLAUDE_CONFIG_DIR": "/w"}, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveAgentProfile(AgentProfile{AgentType: "claude", Name: "home", IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	list, err := d.ListAgentProfiles()
	if err != nil || len(list) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if list[0].Name != "work" || list[0].IsDefault || list[0].Env["CLAUDE_CONFIG_DIR"] != "/w" || !list[1].IsDefault {
		t.Fatalf("預設只能有一個、順序照新增：%+v", list)
	}
	s, err := d.CreateSessionRecord(Session{Name: "x", AgentType: "claude", AgentProfile: "work"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.GetSession(s.ID)
	if err != nil || got.AgentProfile != "work" {
		t.Fatalf("session profile = %q err=%v", got.AgentProfile, err)
	}
	if err := d.DeleteAgentProfile("claude", "work"); !errors.Is(err, ErrAgentProfileInUse) {
		t.Fatalf("在用的帳號不能刪：%v", err)
	}
	if err := d.DeleteAgentProfile("claude", "home"); err != nil {
		t.Fatal(err)
	}
}
