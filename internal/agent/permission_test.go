package agent

import "testing"

func TestNormalizePermissionMode(t *testing.T) {
	if got := NormalizePermissionMode(TypeClaude, "acceptEdits"); got != "acceptEdits" {
		t.Fatalf("claude acceptEdits = %q", got)
	}
	if got := NormalizePermissionMode(TypeCodex, "acceptEdits"); got != "default" {
		t.Fatalf("codex 不該留下 acceptEdits，got %q", got)
	}
	if got := NormalizePermissionMode(TypeCursor, "plan"); got != "default" {
		t.Fatalf("cursor plan = %q", got)
	}
	if got := NormalizePermissionMode(TypeAntigravity, "plan"); got != "plan" {
		t.Fatalf("antigravity plan = %q", got)
	}
	if got := NormalizePermissionMode(TypeGemini, "yolo"); got != "yolo" {
		t.Fatalf("gemini 別名應沿用 antigravity 權限，got %q", got)
	}
	if got := NormalizePermissionMode(TypeKiroACP, "acceptEdits"); got != "default" {
		t.Fatalf("kiroacp acceptEdits = %q", got)
	}
}

func TestAutoModeIsClaudeOnly(t *testing.T) {
	for agentType, want := range map[string]string{TypeClaude: "auto", TypeCursor: "default", TypeCodex: "default"} {
		if got := NormalizePermissionMode(agentType, "auto"); got != want {
			t.Errorf("%s auto = %q, want %q", agentType, got, want)
		}
	}
}
