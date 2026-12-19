package quota

import (
	"context"
	"errors"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func TestKey(t *testing.T) {
	if Key("claude", "") != "claude" || Key("claude", "work") != "claude:work" || Key("gemini", "") != "antigravity" {
		t.Fatal("key 組法不對")
	}
	if p, a := SplitKey("codex:work"); p != "codex" || a != "work" {
		t.Fatalf("split = %s %s", p, a)
	}
}

type accountEchoFetcher struct{ seen []string }

func (f *accountEchoFetcher) Provider() string { return agent.TypeClaude }

func (f *accountEchoFetcher) Fetch(_ context.Context, account *agent.Account) (Snapshot, error) {
	f.seen = append(f.seen, account.AccountName())
	return Snapshot{DisplayText: "ok " + account.AccountName()}, nil
}

func TestServiceCachesPerAccount(t *testing.T) {
	s := NewService()
	f := &accountEchoFetcher{}
	s.fetchers[agent.TypeClaude] = f
	s.SetAccountResolver(func(provider, name string) (*agent.Account, error) {
		if name == "gone" {
			return nil, errors.New("找不到這個帳號")
		}
		return &agent.Account{Name: name}, nil
	})
	if _, err := s.RefreshAfterRun(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RefreshAfterRun(context.Background(), Key("claude", "work")); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("claude:work"); got.DisplayText != "ok work" || got.Account != "work" || got.Provider != "claude" {
		t.Fatalf("work = %+v", got)
	}
	if got := s.Get("claude"); got.DisplayText != "ok " || got.Account != "" {
		t.Fatalf("server = %+v", got)
	}
	if len(f.seen) != 2 || f.seen[0] != "" || f.seen[1] != "work" {
		t.Fatalf("fetch 帶的帳號不對：%v", f.seen)
	}
	if _, ok := s.GetAll()["claude:work"]; !ok {
		t.Fatal("GetAll 應該包含帳號 key")
	}
	if _, err := s.RefreshManual(context.Background(), "claude:gone"); err == nil {
		t.Fatal("不存在的帳號應該回錯")
	}
}
