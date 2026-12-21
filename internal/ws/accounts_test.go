package ws

import (
	"errors"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestCreateSessionUsesDefaultAccount(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/accounts.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	workDir := t.TempDir()
	defs := []agent.AccountDef{
		{Agent: agent.TypeClaude, Name: "personal"},
		{Agent: agent.TypeClaude, Name: "work", Env: map[string]string{"CLAUDE_CONFIG_DIR": workDir}},
	}
	SetAccountSource(func() ([]agent.AccountDef, error) { return defs, nil })
	defer SetAccountSource(nil)

	// #67：沒有帳號勾預設時，新會話用伺服器預設登入，不會自動套用第一個帳號。
	s, err := CreateSession(database, db.Session{Name: "a0", AgentType: agent.TypeClaude})
	if err != nil || s.AgentProfile != "" {
		t.Fatalf("沒勾預設時應該用伺服器預設登入：%+v %v", s, err)
	}
	defs[0].Default = true
	s, err = CreateSession(database, db.Session{Name: "a", AgentType: agent.TypeClaude})
	if err != nil || s.AgentProfile != "personal" {
		t.Fatalf("沒指定時應該用預設帳號：%+v %v", s, err)
	}
	s, err = CreateSession(database, db.Session{Name: "a1", AgentType: agent.TypeClaude, AgentProfile: agent.ServerAccountName})
	if err != nil || s.AgentProfile != "" {
		t.Fatalf("明確選伺服器預設登入時不套用預設帳號：%+v %v", s, err)
	}
	s, err = CreateSession(database, db.Session{Name: "a2", AgentType: agent.TypeCursor, AgentProfile: agent.ServerAccountName})
	if err != nil || s.AgentProfile != "" {
		t.Fatalf("不支援帳號的 agent 選伺服器預設登入也沒關係：%+v %v", s, err)
	}
	s, err = CreateSession(database, db.Session{Name: "a3", AgentType: agent.TypeTelegram, AgentProfile: agent.ServerAccountName})
	if err != nil || s.AgentProfile != "" {
		t.Fatalf("Telegram 會話不存帳號：%+v %v", s, err)
	}
	s, err = CreateSession(database, db.Session{Name: "b", AgentType: agent.TypeClaude, AgentProfile: "work"})
	if err != nil || s.AgentProfile != "work" {
		t.Fatalf("指定帳號：%+v %v", s, err)
	}
	if _, err := CreateSession(database, db.Session{Name: "c", AgentType: agent.TypeClaude, AgentProfile: "gone"}); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("不存在的帳號應該拒絕：%v", err)
	}
	s, err = CreateSession(database, db.Session{Name: "d", AgentType: agent.TypeCursor})
	if err != nil || s.AgentProfile != "" {
		t.Fatalf("不支援帳號的 agent 不設帳號：%+v %v", s, err)
	}

	acc, err := ResolveAccount(agent.TypeClaude, "work")
	if err != nil || acc.Lookup("CLAUDE_CONFIG_DIR", func(string) string { return "" }) == "" {
		t.Fatalf("acc=%+v err=%v", acc, err)
	}
	if acc, err := ResolveAccount(agent.TypeClaude, ""); acc != nil || err != nil {
		t.Fatal("空名稱代表伺服器自己的環境")
	}
}
