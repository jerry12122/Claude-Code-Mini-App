package ws

import (
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestWithReplyOptionsRuleDelivery(t *testing.T) {
	const prompt = "幫我看測試"
	for _, tc := range []struct {
		name, agentType string
		questions       bool
		cliExtra        []string
		system          string
		wantPrompt      string
		wantSystem      string
	}{
		{"claude 走 system prompt", agent.TypeClaude, false, nil, "", prompt, replyOptionsRule},
		{"claude 接在使用者指令後", agent.TypeClaude, false, nil, "用繁中", prompt, "用繁中\n\n" + replyOptionsRule},
		{"claude 自訂了 system prompt 參數", agent.TypeClaude, false, []string{"--append-system-prompt=x"}, "", replyOptionsRule + "\n\n" + prompt, ""},
		{"codex exec 走 developer instructions", agent.TypeCodex, false, nil, "", prompt, replyOptionsRule},
		{"codex questions 模式只在新 thread 讀指令", agent.TypeCodex, true, nil, "", replyOptionsRule + "\n\n" + prompt, ""},
		{"antigravity 不能帶 system prompt", agent.TypeAntigravity, false, nil, "", replyOptionsRule + "\n\n" + prompt, ""},
		{"cursor", agent.TypeCursor, false, nil, "", replyOptionsRule + "\n\n" + prompt, ""},
		{"kiro acp", agent.TypeKiroACP, false, nil, "", replyOptionsRule + "\n\n" + prompt, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotPrompt, gotSystem := withReplyOptionsRule(tc.agentType, tc.questions, tc.cliExtra, prompt, tc.system)
			if gotPrompt != tc.wantPrompt || gotSystem != tc.wantSystem {
				t.Errorf("prompt=%q system=%q; want prompt=%q system=%q", gotPrompt, gotSystem, tc.wantPrompt, tc.wantSystem)
			}
		})
	}
}

// 斜線指令（例如 /compact）前面加字會讓 CLI 當成一般文字，所以 prompt 模式不加。
func TestWithReplyOptionsRuleKeepsSlashCommand(t *testing.T) {
	gotPrompt, gotSystem := withReplyOptionsRule(agent.TypeCursor, false, nil, " /compact", "")
	if gotPrompt != " /compact" || gotSystem != "" {
		t.Errorf("slash command changed: prompt=%q system=%q", gotPrompt, gotSystem)
	}
}

func TestReplyOptionsRuleNamesFence(t *testing.T) {
	if !strings.Contains(replyOptionsRule, "```"+ReplyOptionsLang+"\n") {
		t.Fatalf("rule must show the %q fence the frontend parses", ReplyOptionsLang)
	}
}

func TestReplyOptionsEnabled(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/reply-options.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	newSession := func(agentType, inputMode string) *db.Session {
		s, err := database.CreateSessionWithInstruction("s", "", t.TempDir(), "default", agentType, nil, inputMode, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	enabled := func(s *db.Session) bool {
		h := &wsConn{database: database, sessionID: s.ID}
		return h.replyOptionsEnabled(s)
	}

	claude := newSession(agent.TypeClaude, "agent")
	if !enabled(claude) {
		t.Error("沒有設定時應預設開啟")
	}
	if enabled(newSession(agent.TypeClaude, "shell")) {
		t.Error("shell 模式不應加規則")
	}
	if enabled(newSession(agent.TypeTelegram, "agent")) {
		t.Error("Telegram 會話不應加規則")
	}

	pm, worker := newSession(agent.TypeClaude, "agent"), newSession(agent.TypeCodex, "agent")
	if _, err := database.CreateRoom("room", []db.RoomMember{{SessionID: pm.ID, Role: db.RoomRolePM}, {SessionID: worker.ID, Role: db.RoomRoleWorker}}); err != nil {
		t.Fatal(err)
	}
	if enabled(pm) || enabled(worker) {
		t.Error("Room 內的會話不應加規則")
	}

	if _, err := database.PutGeneralSettings([]byte(`{"replyOptionsDisabled":true}`)); err != nil {
		t.Fatal(err)
	}
	if enabled(claude) {
		t.Error("關閉設定後不應加規則")
	}
}

// 回報完工作、最後一句問「要不要我做…」的是非題，也要附「好／先不要」。
func TestReplyOptionsRuleCoversYesNoQuestion(t *testing.T) {
	for _, want := range []string{"是非題", "「好」", "「先不要」", "就算回覆前面是在回報已經做完的工作"} {
		if !strings.Contains(replyOptionsRule, want) {
			t.Fatalf("規則缺少 %q", want)
		}
	}
	if strings.Contains(replyOptionsRule, "工作已完成或只是回報結果") {
		t.Fatal("「只是回報結果」不能再蓋過最後的是非題")
	}
}
