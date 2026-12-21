package agent

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAccountResolveExpandsHome(t *testing.T) {
	home := filepath.Join(string(filepath.Separator)+"home", "u")
	if runtime.GOOS == "windows" {
		home = `C:\Users\u`
	}
	d := AccountDef{Agent: TypeClaude, Name: "work", Env: map[string]string{"CLAUDE_CONFIG_DIR": "~/.claude-work", "ANTHROPIC_BASE_URL": "https://x"}, Unset: []string{"ANTHROPIC_API_KEY"}}
	acc, err := d.Resolve(home)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".claude-work")
	if got := acc.Lookup("CLAUDE_CONFIG_DIR", func(string) string { return "" }); got != want {
		t.Fatalf("CLAUDE_CONFIG_DIR = %q, want %q", got, want)
	}
	if acc.Lookup("ANTHROPIC_API_KEY", func(string) string { return "server-key" }) != "" {
		t.Fatal("unset 的變數應該讀不到")
	}
}

func TestAccountResolveRejects(t *testing.T) {
	cases := []AccountDef{
		{Agent: TypeAntigravity, Name: "work"},
		{Agent: TypeClaude, Name: "Work"},
		{Agent: TypeClaude, Name: "work", Env: map[string]string{"BAD-KEY": "x"}},
		{Agent: TypeClaude, Name: "work", Env: map[string]string{"CLAUDE_CONFIG_DIR": "relative/dir"}},
		{Agent: TypeClaude, Name: "work", Env: map[string]string{"CLAUDE_CONFIG_DIR": "~bob/x"}},
		{Agent: TypeCodex, Name: "work", Unset: []string{"A B"}},
	}
	for i, d := range cases {
		if _, err := d.Resolve("/home/u"); err == nil {
			t.Fatalf("case %d 應該失敗：%+v", i, d)
		}
	}
}

func TestAccountEnv(t *testing.T) {
	acc := &Account{Name: "work", Set: []EnvVar{{Key: "CODEX_HOME", Value: "/w"}}, Unset: []string{"CODEX_API_KEY"}}
	base := []string{"PATH=/bin", "CODEX_HOME=/old", "CODEX_API_KEY=k", "=C:=C:\\x"}
	got := strings.Join(acc.Env(base), "|")
	if strings.Contains(got, "/old") || strings.Contains(got, "CODEX_API_KEY") || !strings.Contains(got, "CODEX_HOME=/w") || !strings.Contains(got, "PATH=/bin") || !strings.Contains(got, "=C:=C:\\x") {
		t.Fatalf("env = %s", got)
	}
	var none *Account
	if len(none.Env(base)) != len(base) {
		t.Fatal("nil 帳號應該原樣回傳")
	}
}

func TestMergeAndDefault(t *testing.T) {
	cfg := []AccountDef{{Agent: TypeClaude, Name: "work", Label: "從設定檔"}}
	web := []AccountDef{{Agent: TypeClaude, Name: "work", Label: "網頁"}, {Agent: TypeClaude, Name: "home", Default: true}, {Agent: TypeCodex, Name: "w"}}
	all := MergeAccountDefs(cfg, web)
	if len(all) != 3 {
		t.Fatalf("all = %+v", all)
	}
	d, _ := FindAccountDef(all, TypeClaude, "work")
	if !d.FromConfig || d.Label != "從設定檔" {
		t.Fatalf("同名應以 config.yaml 為準：%+v", d)
	}
	if DefaultAccountName(all, TypeClaude) != "home" || DefaultAccountName(all, TypeCursor) != "" {
		t.Fatal("預設帳號不對")
	}
	// #67：沒有帳號勾預設時不取列表第一個，改用伺服器預設登入（空字串）。
	if got := DefaultAccountName(all, TypeCodex); got != "" {
		t.Fatalf("沒勾預設時應回空字串，got %q", got)
	}
	if ValidAccountName(ServerAccountName) {
		t.Fatal("ServerAccountName 不能是合法的帳號名稱，否則會跟使用者的帳號撞名")
	}
}
