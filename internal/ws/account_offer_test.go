package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
)

func TestBuildAccountOffer(t *testing.T) {
	workDir, fullDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	SetAccountSource(func() ([]agent.AccountDef, error) {
		return []agent.AccountDef{
			{Agent: agent.TypeClaude, Name: "personal", Env: map[string]string{"CLAUDE_CONFIG_DIR": homeDir, "ANTHROPIC_API_KEY": "k"}},
			{Agent: agent.TypeClaude, Name: "work", Label: "公司", Env: map[string]string{"CLAUDE_CONFIG_DIR": workDir, "ANTHROPIC_API_KEY": "k"}},
			{Agent: agent.TypeClaude, Name: "full", Env: map[string]string{"CLAUDE_CONFIG_DIR": fullDir, "ANTHROPIC_API_KEY": "k"}},
			{Agent: agent.TypeClaude, Name: "nologin", Env: map[string]string{"CLAUDE_CONFIG_DIR": t.TempDir()}, Unset: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}},
		}, nil
	})
	defer SetAccountSource(nil)
	svc := quota.NewService()
	svc.Store(quota.Key("claude", "work"), quota.Snapshot{Windows: []quota.Window{{Key: "session", Percent: pct(100), ResetsAt: "15:00"}}})
	svc.Store(quota.Key("claude", "full"), quota.Snapshot{Windows: []quota.Window{{Key: "session", Percent: pct(95)}}})
	svc.Store(quota.Key("claude", "personal"), quota.Snapshot{Windows: []quota.Window{{Key: "session", Percent: pct(20)}}})

	label, resets, ok := exhaustedWindow(svc.Get(quota.Key("claude", "work")), 100)
	if !ok || resets != "15:00" || label == "" {
		t.Fatalf("work 應該是用滿：%q %q %v", label, resets, ok)
	}
	offer := buildAccountOffer(svc, agent.TypeClaude, "work", 90)
	if offer == nil || offer.Label != "公司" || len(offer.Candidates) != 1 || offer.Candidates[0].Name != "personal" || *offer.Candidates[0].Percent != 20 {
		t.Fatalf("offer = %+v", offer)
	}
	// 用伺服器預設登入的會話（空字串）不能被當成預設帳號，預設帳號也要列進候選。
	offer = buildAccountOffer(svc, agent.TypeClaude, "", 90)
	if offer == nil || offer.Account != "" || offer.Label != "伺服器預設登入" || len(offer.Candidates) != 1 || offer.Candidates[0].Name != "personal" {
		t.Fatalf("伺服器預設登入的 offer = %+v", offer)
	}
	if buildAccountOffer(svc, agent.TypeAntigravity, "", 90) != nil {
		t.Fatal("agy 不支援多帳號，不提醒")
	}
}
