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
	SetAccountSource(func() ([]agent.AccountDef, error) {
		return []agent.AccountDef{
			{Agent: agent.TypeClaude, Name: "personal"},
			{Agent: agent.TypeClaude, Name: "work", Env: map[string]string{"CLAUDE_CONFIG_DIR": workDir}},
		}, nil
	})
	defer SetAccountSource(nil)

	s, err := CreateSession(database, db.Session{Name: "a", AgentType: agent.TypeClaude})
	if err != nil || s.AgentProfile != "personal" {
		t.Fatalf("沒指定時應該用預設帳號：%+v %v", s, err)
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
