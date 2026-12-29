package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// 測試二進位自己當被執行的指令（helper process），由 MCP_SECRET_HELPER 指定行為。
func init() {
	mode := os.Getenv("MCP_SECRET_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "env":
		fmt.Print("password is " + os.Getenv("API_TOKEN"))
	case "stdin":
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Print("got:" + line)
	case "args":
		fmt.Print(strings.Join(os.Args[1:], "|"))
	case "pwd":
		wd, _ := os.Getwd()
		fmt.Print(wd)
	case "sleep":
		time.Sleep(time.Minute)
	case "cut":
		// 輸出剛好在 hunter2 的 hunt 之後被上限截斷。
		fmt.Print(strings.Repeat("x", 64*1024-4) + "hunter2")
	case "drain":
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
	os.Exit(0)
}

type secretEnv struct {
	d *deps
	s *db.Session
}

func newSecretEnv(t *testing.T, name string) *secretEnv {
	t.Helper()
	database, err := db.Open(t.TempDir() + "/secret.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	s, err := database.CreateSession(name, "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	ws.SecretVault().RevokeAll()
	t.Cleanup(func() { ws.SecretVault().RevokeAll() })
	return &secretEnv{d: &deps{db: database}, s: s}
}

func (e *secretEnv) put(t *testing.T, id, value string, ttl, maxUses int) {
	t.Helper()
	if err := ws.SecretVault().Put(id, "", []byte(value), ttl, maxUses); err != nil {
		t.Fatal(err)
	}
}

func (e *secretEnv) request(t *testing.T, id string) ws.SecretRequestResult {
	t.Helper()
	_, out, err := e.d.requestSecret(context.Background(), nil, requestSecretIn{SessionID: e.s.ID, SecretID: id, Description: "d"})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *secretEnv) run(in runWithSecretIn) (runWithSecretOut, error) {
	in.SessionID = e.s.ID
	_, out, err := e.d.runWithSecret(context.Background(), nil, in)
	return out, err
}

// runApproved 等同使用者按了「核准一次」後 agent 帶 approval_id 重呼叫。
func (e *secretEnv) runApproved(t *testing.T, in runWithSecretIn) (runWithSecretOut, error) {
	t.Helper()
	out, err := e.run(in)
	if err != nil || out.Status != "approval_pending" {
		return out, err
	}
	if err := ws.DecideCommandApproval(e.s.ID, out.ApprovalID, true, false); err != nil {
		t.Fatal(err)
	}
	in.ApprovalID = out.ApprovalID
	return e.run(in)
}

func helperExe(t *testing.T, mode string) string {
	t.Helper()
	t.Setenv("MCP_SECRET_HELPER", mode)
	return os.Args[0]
}

// namedCopy 把測試二進位複製成指定檔名（例如 python），用來測直譯器核准。
func namedCopy(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dst := filepath.Join(t.TempDir(), name)
	src, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, src, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

// --- request_secret / list / revoke ---

func TestSecretRequestAlreadyStored(t *testing.T) {
	e := newSecretEnv(t, "stored")
	e.put(t, "sudo-main", "pw", 300, 0)
	out := e.request(t, "sudo-main")
	if out.Status != "stored" || out.RemainingSeconds <= 0 || out.PromptID != "" {
		t.Fatalf("out=%+v", out)
	}
	if len(ws.PendingSecretPrompts(e.s.ID)) != 0 {
		t.Fatal("已有密文不應建立提示")
	}
}

func TestSecretRequestPendingAndPollReusesPrompt(t *testing.T) {
	e := newSecretEnv(t, "pending")
	first := e.request(t, "api-token")
	t.Cleanup(func() { _ = ws.CancelSecretPrompt(e.s.ID, first.PromptID) })
	if first.Status != "pending" || first.PromptID == "" {
		t.Fatalf("first=%+v", first)
	}
	again := e.request(t, "api-token")
	if again.Status != "pending" || again.PromptID != first.PromptID {
		t.Fatalf("輪詢應回同一個 prompt_id: %+v", again)
	}
	if n := len(ws.PendingSecretPrompts(e.s.ID)); n != 1 {
		t.Fatalf("應只有一張卡，得到 %d", n)
	}
}

func TestSecretRequestCancelledReportedOnce(t *testing.T) {
	e := newSecretEnv(t, "cancel")
	first := e.request(t, "cancel-me")
	if err := ws.CancelSecretPrompt(e.s.ID, first.PromptID); err != nil {
		t.Fatal(err)
	}
	if got := e.request(t, "cancel-me"); got.Status != "cancelled" {
		t.Fatalf("got=%+v", got)
	}
	next := e.request(t, "cancel-me")
	t.Cleanup(func() { _ = ws.CancelSecretPrompt(e.s.ID, next.PromptID) })
	if next.Status != "pending" || next.PromptID == first.PromptID {
		t.Fatalf("下一次應建立新提示: %+v", next)
	}
}

func TestSecretRequestUnknownSession(t *testing.T) {
	e := newSecretEnv(t, "x")
	_, _, err := e.d.requestSecret(context.Background(), nil, requestSecretIn{SessionID: "no-such-session", SecretID: "k"})
	if err == nil || !strings.Contains(err.Error(), "no-such-session") {
		t.Fatalf("應回指名問題的錯誤: %v", err)
	}
	if len(ws.PendingSecretPrompts("no-such-session")) != 0 {
		t.Fatal("不應建立提示")
	}
}

func TestSecretListAndRevoke(t *testing.T) {
	e := newSecretEnv(t, "list")
	e.put(t, "a", "value-aaa", 60, 0)
	e.put(t, "b", "value-bbb", 60, 1)
	_, list, err := e.d.listSecrets(context.Background(), nil, struct{}{})
	if err != nil || len(list.Secrets) != 2 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "value-") {
		t.Fatalf("清單含密文: %s", raw)
	}
	if _, _, err := e.d.revokeSecret(context.Background(), nil, revokeSecretIn{SecretID: "nope"}); err == nil {
		t.Fatal("未知 id 應回找不到")
	}
	if _, out, err := e.d.revokeSecret(context.Background(), nil, revokeSecretIn{SecretID: "a"}); err != nil || !out.OK {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	e.put(t, "c", "value-ccc", 60, 0)
	_, all, err := e.d.revokeAllSecrets(context.Background(), nil, struct{}{})
	if err != nil || all.Revoked != 2 {
		t.Fatalf("all=%+v err=%v", all, err)
	}
	if _, list, _ := e.d.listSecrets(context.Background(), nil, struct{}{}); len(list.Secrets) != 0 {
		t.Fatalf("撤銷全部後清單應為空: %+v", list)
	}
}

// --- run_with_secret ---

func TestSecretRunEnvInjectionRedacts(t *testing.T) {
	e := newSecretEnv(t, "env")
	e.put(t, "token-1", "hunter2", 300, 0)
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "token-1", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "completed" || out.ExitCode == nil || *out.ExitCode != 0 || out.Stdout != "password is [REDACTED]" {
		t.Fatalf("out=%+v", out)
	}
}

func TestSecretRunStdinInjection(t *testing.T) {
	e := newSecretEnv(t, "stdin")
	e.put(t, "sudo-main", "hunter2", 300, 0)
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "sudo-main", Executable: helperExe(t, "stdin"), Stdin: true})
	if err != nil || out.Status != "completed" || !strings.HasPrefix(out.Stdout, "got:[REDACTED]") {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestSecretRunInvalidInjectionMode(t *testing.T) {
	e := newSecretEnv(t, "bad")
	e.put(t, "k", "hunter2", 300, 0)
	exe := helperExe(t, "env")
	for name, in := range map[string]runWithSecretIn{
		"兩種都設":  {SecretID: "k", Executable: exe, EnvVar: "X", Stdin: true},
		"兩種都沒":  {SecretID: "k", Executable: exe},
		"變數名無效": {SecretID: "k", Executable: exe, EnvVar: "BAD=NAME"},
	} {
		if _, err := e.run(in); err == nil {
			t.Fatalf("%s 應回錯誤", name)
		}
	}
	if info, _ := ws.SecretVault().Info("k"); info.UseCount != 0 {
		t.Fatal("無效請求不應啟動行程或計次")
	}
}

func TestSecretRunSecretRequired(t *testing.T) {
	e := newSecretEnv(t, "missing")
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "absent", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN"})
	if err != nil || out.Status != "secret_required" || !strings.Contains(out.Message, "request_secret") {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestSecretRunArgsAreLiteral(t *testing.T) {
	e := newSecretEnv(t, "args")
	e.put(t, "k", "hunter2", 300, 0)
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "k", Executable: helperExe(t, "args"), Args: []string{"; rm -rf ~"}, EnvVar: "API_TOKEN"})
	if err != nil || out.Stdout != "; rm -rf ~" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestSecretRunTruncationDropsSecretPrefix(t *testing.T) {
	e := newSecretEnv(t, "cut")
	e.put(t, "k", "hunter2", 300, 0)
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "k", Executable: helperExe(t, "cut"), EnvVar: "API_TOKEN"})
	if err != nil || !out.Truncated {
		t.Fatalf("out truncated=%v err=%v", out.Truncated, err)
	}
	for _, p := range []string{"h", "hu", "hun", "hunt"} {
		if strings.HasSuffix(out.Stdout, p) {
			t.Fatalf("結尾不該留密文前綴 %q", p)
		}
	}
	if !strings.HasSuffix(out.Stdout, "x") {
		t.Fatalf("應只剩 x: ...%q", out.Stdout[max(0, len(out.Stdout)-8):])
	}
}

func TestSecretRunSingleUseConsumedAndStillRedacted(t *testing.T) {
	e := newSecretEnv(t, "once")
	e.put(t, "once", "hunter2", 300, 1)
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "once", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN"})
	if err != nil || out.Stdout != "password is [REDACTED]" {
		t.Fatalf("單次密文用完後輸出仍須遮罩: %+v err=%v", out, err)
	}
	if _, ok := ws.SecretVault().Info("once"); ok {
		t.Fatal("單次密文啟動行程後應不在庫內")
	}
}

func TestSecretRunTimeout(t *testing.T) {
	e := newSecretEnv(t, "timeout")
	e.put(t, "k", "hunter2", 300, 0)
	start := time.Now()
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "k", Executable: helperExe(t, "sleep"), EnvVar: "API_TOKEN", TimeoutSeconds: 1})
	if err != nil || out.Status != "timed_out" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if time.Since(start) > 15*time.Second {
		t.Fatal("逾時沒有及時返回")
	}
}

func TestSecretRunWorkdir(t *testing.T) {
	e := newSecretEnv(t, "wd")
	e.put(t, "k", "hunter2", 300, 0)
	exe := helperExe(t, "pwd")
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "k", Executable: exe, EnvVar: "API_TOKEN"})
	want, _ := filepath.EvalSymlinks(e.s.WorkDir)
	got, _ := filepath.EvalSymlinks(out.Stdout)
	if err != nil || got != want {
		t.Fatalf("預設工作目錄應是 session 的: got %q want %q err=%v", out.Stdout, want, err)
	}
	if _, err := e.runApproved(t, runWithSecretIn{SecretID: "k", Executable: exe, EnvVar: "API_TOKEN", Workdir: filepath.Join(e.s.WorkDir, "nope")}); err == nil {
		t.Fatal("不存在的工作目錄應回錯誤")
	}
}

// --- 直譯器核准 ---

func TestSecretRunInterpreterNeedsApprovalThenRunsOnce(t *testing.T) {
	e := newSecretEnv(t, "interp")
	e.put(t, "k", "hunter2", 300, 0)
	python := namedCopy(t, "python")
	t.Setenv("MCP_SECRET_HELPER", "env")
	in := runWithSecretIn{SecretID: "k", Executable: python, Args: []string{"-c", "1"}, EnvVar: "API_TOKEN"}

	first, err := e.run(in)
	if err != nil || first.Status != "approval_pending" || first.ApprovalID == "" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	if n := len(ws.PendingCommandApprovals(e.s.ID)); n != 1 {
		t.Fatalf("應顯示一張核准卡: %d", n)
	}
	if info, _ := ws.SecretVault().Info("k"); info.UseCount != 0 {
		t.Fatal("核准前不應啟動行程")
	}

	if err := ws.DecideCommandApproval(e.s.ID, first.ApprovalID, true, false); err != nil {
		t.Fatal(err)
	}
	in.ApprovalID = first.ApprovalID
	changed := in
	changed.Args = []string{"-c", "2"}
	if out, _ := e.run(changed); out.Status != "approval_pending" || out.ApprovalID == first.ApprovalID {
		t.Fatalf("引數改變不能沿用核准: %+v", out)
	}
	ran, err := e.run(in)
	if err != nil || ran.Status != "completed" || ran.Stdout != "password is [REDACTED]" {
		t.Fatalf("核准後應執行: %+v err=%v", ran, err)
	}
	if again, _ := e.run(in); again.Status != "approval_pending" || again.ApprovalID == first.ApprovalID {
		t.Fatalf("核准用盡後應要新核准: %+v", again)
	}
}

func TestSecretRunInterpreterDenied(t *testing.T) {
	e := newSecretEnv(t, "deny")
	e.put(t, "k", "hunter2", 300, 0)
	in := runWithSecretIn{SecretID: "k", Executable: "PowerShell.EXE", Args: []string{"-c", "x"}, EnvVar: "API_TOKEN"}
	first, _ := e.run(in)
	if first.Status != "approval_pending" {
		t.Fatalf("大小寫與 .exe 應被辨識為直譯器: %+v", first)
	}
	_ = ws.DecideCommandApproval(e.s.ID, first.ApprovalID, false, false)
	in.ApprovalID = first.ApprovalID
	if out, _ := e.run(in); out.Status != "denied" {
		t.Fatalf("out=%+v", out)
	}
}

// --- 結果、錯誤、日誌都不含密文；密文與 session 無關 ---

func TestSecretErrorsNeverContainSecret(t *testing.T) {
	e := newSecretEnv(t, "errs")
	const secret = "hunter2-leak-canary"
	e.put(t, "k", secret, 300, 0)
	cases := []runWithSecretIn{
		{SecretID: "k", Executable: "definitely-not-a-real-binary-xyz", EnvVar: "API_TOKEN"},
		{SecretID: "k", Executable: "definitely-not-a-real-binary-xyz", Stdin: true},
		{SecretID: "k", Executable: "x", EnvVar: "A=B"},
		{SecretID: "k", Executable: "x"},
		{SecretID: "k", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN", Workdir: filepath.Join(e.s.WorkDir, "missing")},
	}
	for i, in := range cases {
		out, err := e.run(in)
		blob, _ := json.Marshal(out)
		text := string(blob)
		if err != nil {
			text += err.Error()
		}
		if strings.Contains(text, secret) {
			t.Fatalf("case %d 的結果或錯誤含密文: %s", i, text)
		}
	}
	// 過期的密文：錯誤文字不含密文。
	e.put(t, "short", secret, 1, 0)
	time.Sleep(1100 * time.Millisecond)
	out, err := e.runApproved(t, runWithSecretIn{SecretID: "short", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN"})
	blob, _ := json.Marshal(out)
	if err != nil || out.Status != "secret_required" || strings.Contains(string(blob), secret) {
		t.Fatalf("out=%s err=%v", blob, err)
	}
}

func TestSecretSharedAcrossSessions(t *testing.T) {
	a := newSecretEnv(t, "A")
	b, err := a.d.db.CreateSession("B", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	a.put(t, "shared", "hunter2", 300, 0)
	_, req, err := a.d.requestSecret(context.Background(), nil, requestSecretIn{SessionID: b.ID, SecretID: "shared"})
	if err != nil || req.Status != "stored" {
		t.Fatalf("其他 session 以相同 id 應看到 stored: %+v err=%v", req, err)
	}
	out, err := (&secretEnv{d: a.d, s: b}).runApproved(t, runWithSecretIn{
		SecretID: "shared", Executable: helperExe(t, "env"), EnvVar: "API_TOKEN",
	})
	if err != nil || out.Status != "completed" || out.Stdout != "password is [REDACTED]" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

// 版本化、帶路徑或被 launcher 包裝的直譯器，用途要寫成「執行任何內容」。
func TestSecretInterpreterDetection(t *testing.T) {
	cases := []struct {
		exe  string
		args []string
		want bool
	}{
		{"python", nil, true},
		{"python3.12", nil, true},
		{`C:\Python312\python.EXE`, nil, true},
		{"/usr/bin/pypy3", nil, true},
		{"pwsh-preview", nil, true},
		{"Rscript", nil, true},
		{"env", []string{"python", "-c", "1"}, true},
		{"sudo", []string{"-S", "bash", "-c", "x"}, true},
		{"nohup", []string{"node", "a.js"}, true},
		{"sudo", []string{"-S", "ls"}, false},
		{"env", []string{"FOO=1", "ls"}, false},
		{"curl", []string{"-H", "python"}, false},
		{"git", nil, false},
	}
	for _, tc := range cases {
		if got := isInterpreter(tc.exe, tc.args); got != tc.want {
			t.Errorf("isInterpreter(%q, %v) = %v，預期 %v", tc.exe, tc.args, got, tc.want)
		}
	}
}

func TestSecretRequestRejectsDisabledAgentSession(t *testing.T) {
	e := newSecretEnv(t, "disabled")
	s, err := e.d.db.CreateSession("off", "", t.TempDir(), "default", agent.TypeKiro, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.d.requestSecret(context.Background(), nil, requestSecretIn{SessionID: s.ID, SecretID: "k"}); err == nil {
		t.Fatal("agent 已停用的 session 不應建立提示")
	}
	if len(ws.PendingSecretPrompts(s.ID)) != 0 {
		t.Fatal("不應建立提示")
	}
}

// 打錯執行檔名稱不可燒掉單次密文，也不必先跳核准卡。
func TestSecretRunMissingExecutableKeepsSingleUse(t *testing.T) {
	e := newSecretEnv(t, "missing")
	e.put(t, "once", "hunter2", 300, 1)
	for _, exe := range []string{"definitely-not-a-command", "./nope", filepath.Join(t.TempDir(), "python")} {
		if _, err := e.run(runWithSecretIn{SecretID: "once", Executable: exe, EnvVar: "API_TOKEN"}); err == nil {
			t.Fatalf("%s 應失敗", exe)
		}
		if info, ok := ws.SecretVault().Info("once"); !ok || info.UseCount != 0 {
			t.Fatalf("%s 之後密文應原封不動: %+v ok=%v", exe, info, ok)
		}
	}
	if n := len(ws.PendingCommandApprovals(e.s.ID)); n != 0 {
		t.Fatalf("不該跳核准卡: %d", n)
	}
}
