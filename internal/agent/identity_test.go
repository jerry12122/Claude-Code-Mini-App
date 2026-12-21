package agent

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadClaudeIdentity(t *testing.T) {
	dir := t.TempDir()
	acc := &Account{Name: "work", Set: []EnvVar{{Key: "CLAUDE_CONFIG_DIR", Value: dir}}, Unset: []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"}}
	if got := ReadAccountIdentity(TypeClaude, acc); got != (AccountIdentity{}) {
		t.Fatalf("沒有登入檔時應該全空：%+v", got)
	}
	writeFile(t, filepath.Join(dir, ".claude.json"), `{"projects":{},"oauthAccount":{"emailAddress":" work@example.com ","organizationName":"Acme"}}`)
	writeFile(t, filepath.Join(dir, ".credentials.json"), `{"claudeAiOauth":{"accessToken":"secret-token","subscriptionType":"Max"}}`)
	got := ReadAccountIdentity(TypeClaude, acc)
	want := AccountIdentity{Email: "work@example.com", Plan: "max", Org: "Acme", Method: AuthMethodOAuth}
	if got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}

	// 帳號設了 API key：claude 會用 key，不顯示訂閱登入的 email
	keyed := &Account{Name: "k", Set: []EnvVar{{Key: "CLAUDE_CONFIG_DIR", Value: dir}, {Key: "ANTHROPIC_API_KEY", Value: "sk"}}}
	if got := ReadAccountIdentity(TypeClaude, keyed); got != (AccountIdentity{Method: AuthMethodAPIKey}) {
		t.Fatalf("API key：%+v", got)
	}

	// 壞掉的 JSON 不出錯，當作讀不到
	writeFile(t, filepath.Join(dir, ".claude.json"), `{"oauthAccount":`)
	if got := ReadAccountIdentity(TypeClaude, acc); got.Email != "" || got.Plan != "max" {
		t.Fatalf("壞檔：%+v", got)
	}
}

func TestReadClaudeIdentityDefaultUsesHomeFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "")
	writeFile(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"emailAddress":"me@example.com"}}`)
	got := ReadAccountIdentity(TypeClaude, nil)
	if got.Email != "me@example.com" || got.Method != AuthMethodOAuth {
		t.Fatalf("沒設 CLAUDE_CONFIG_DIR 時讀家目錄的 .claude.json：%+v", got)
	}
}

func TestReadCodexIdentity(t *testing.T) {
	dir := t.TempDir()
	acc := &Account{Name: "w", Set: []EnvVar{{Key: "CODEX_HOME", Value: dir}}, Unset: []string{"CODEX_API_KEY"}}
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"c@example.com","https://api.openai.com/auth":{"chatgpt_plan_type":"plus"}}`))
	writeFile(t, filepath.Join(dir, "auth.json"), `{"OPENAI_API_KEY":null,"tokens":{"id_token":"e30.`+payload+`.sig","access_token":"x"}}`)
	got := ReadAccountIdentity(TypeCodex, acc)
	if got != (AccountIdentity{Email: "c@example.com", Plan: "plus", Method: AuthMethodOAuth}) {
		t.Fatalf("got %+v", got)
	}
	writeFile(t, filepath.Join(dir, "auth.json"), `{"OPENAI_API_KEY":"sk-x"}`)
	if got := ReadAccountIdentity(TypeCodex, acc); got != (AccountIdentity{Method: AuthMethodAPIKey}) {
		t.Fatalf("auth.json 只有 API key：%+v", got)
	}
	writeFile(t, filepath.Join(dir, "auth.json"), `{"tokens":{"id_token":"not-a-jwt"}}`)
	if got := ReadAccountIdentity(TypeCodex, acc); got != (AccountIdentity{Method: AuthMethodOAuth}) {
		t.Fatalf("id_token 解不開時仍看得出是訂閱登入：%+v", got)
	}
	if got := ReadAccountIdentity(TypeCursor, nil); got != (AccountIdentity{}) {
		t.Fatalf("不支援的 agent：%+v", got)
	}
}
