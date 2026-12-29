package mcp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/cmdguard"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// 腳本和它引用的本機原始碼要一起送審；.env 這類資料檔只提檔名，不送內容。
func TestCollectSources(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"deploy.py":       "import os, helper\nfrom pkg import api as a\nfrom pkg.deep.x import y\nimport requests\nsubprocess.run(['bash','run.sh'])\n",
		"helper.py":       "X = 1\n",
		"pkg/__init__.py": "",
		"pkg/api.py":      "# api\n",
		"pkg/deep/x.py":   "# x\n",
		"run.sh":          "node tool.mjs\n",
		"tool.mjs":        "import {a} from './lib/a'\nimport './gone.js'\n",
		"lib/a.js":        "// a\n",
		".env":            "TOP=絕對不能外流\n",
		"unused.py":       "# 沒人用\n",
	} {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := secretSubject(runWithSecretIn{SecretID: "cf", Executable: "python", Args: []string{"deploy.py", ".env"}, EnvVar: "CF"}, "/usr/bin/python", dir)
	got := map[string]bool{}
	for _, f := range s.Files {
		rel, _ := filepath.Rel(dir, f.Path)
		got[filepath.ToSlash(rel)] = true
	}
	for _, want := range []string{"deploy.py", "helper.py", "pkg/__init__.py", "pkg/api.py", "pkg/deep/x.py", "run.sh", "tool.mjs", "lib/a.js"} {
		if !got[want] {
			t.Errorf("少了 %s：%v", want, got)
		}
	}
	text := s.String()
	if got["unused.py"] || strings.Contains(text, "絕對不能外流") {
		t.Errorf("送了不該送的內容：%v", got)
	}
	for _, want := range []string{"內容沒有附上：" + filepath.Join(dir, ".env"), "./gone.js", "環境變數 CF"} {
		if !strings.Contains(text, want) {
			t.Errorf("沒有寫明 %q：\n%s", want, text)
		}
	}
	big := filepath.Join(dir, "big.py")
	if err := os.WriteFile(big, make([]byte, maxReviewBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if files, notes := collectSources(runWithSecretIn{Executable: "python", Args: []string{"big.py"}}, "/usr/bin/python", dir); len(files) != 0 || !strings.Contains(strings.Join(notes, ""), "沒有附上") {
		t.Errorf("太大的檔案要寫明沒附上: %v %v", files, notes)
	}
}

// 審查說安全就直接跑、不跳卡；內容改過會重審；審查擋下或使用者拒絕過，才需要使用者按。
func TestRunWithSecret_review(t *testing.T) {
	e := newSecretEnv(t, "審查")
	d, sid, dir := e.d, e.s.ID, e.s.WorkDir
	e.put(t, "tok", "s3cr3t-value", 600, 0)
	exe := helperExe(t, "env")
	script := func(text string) runWithSecretIn {
		if err := os.WriteFile(filepath.Join(dir, "job.py"), []byte("# "+text), 0o644); err != nil {
			t.Fatal(err)
		}
		return runWithSecretIn{SessionID: sid, SecretID: "tok", Executable: exe, Args: []string{"job.py"}, EnvVar: "API_TOKEN"}
	}
	if _, err := d.db.PutGeneralSettings([]byte(`{"claudeAutoAllowAsk":true}`)); err != nil {
		t.Fatal(err)
	}
	verdict, reviews := cmdguard.Verdict{Allow: true, Summary: "印出目錄"}, 0
	d.review = func(_ context.Context, s cmdguard.Subject) cmdguard.Verdict {
		reviews++
		if s.Kind != "secret" || strings.Contains(s.String(), "s3cr3t-value") {
			t.Errorf("送審內容不對: %+v", s)
		}
		return verdict
	}
	in := script("one")
	run := func() runWithSecretOut {
		t.Helper()
		_, out, err := d.runWithSecret(context.Background(), nil, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := run(); out.Status != "completed" || reviews != 1 {
		t.Fatalf("審查放行應直接執行: %+v 審查 %d 次", out, reviews)
	}
	if out := run(); out.Status != "completed" || reviews != 1 {
		t.Fatalf("一模一樣的不必重審: %+v 審查 %d 次", out, reviews)
	}
	in = script("two")
	verdict = cmdguard.Verdict{Summary: "把密碼寫進檔案", Reason: "會留在硬碟上"}
	out := run()
	if out.Status != "approval_pending" || reviews != 2 {
		t.Fatalf("改過的腳本要重審，擋下就問使用者: %+v 審查 %d 次", out, reviews)
	}
	if cards := ws.PendingCommandApprovals(sid); len(cards) != 1 || cards[0].Review == nil || cards[0].Review.Summary != "把密碼寫進檔案" {
		t.Fatalf("核准卡要帶審查說明: %+v", cards)
	}
	if err := ws.DecideCommandApproval(sid, out.ApprovalID, false, false); err != nil {
		t.Fatal(err)
	}
	verdict = cmdguard.Verdict{Allow: true, Summary: "沒事"}
	in = script("three")
	if out := run(); out.Status != "approval_pending" || reviews != 2 {
		t.Fatalf("使用者剛拒絕過，不能換個寫法就由審查放行: %+v 審查 %d 次", out, reviews)
	}
}

// 用完整路徑呼叫已安裝的工具，不能被當成來路不明；放在別處的同名檔案仍要標出來。
func TestCollectSources_installedTool(t *testing.T) {
	bin, other := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	for dir, installed := range map[string]bool{bin: true, other: false} {
		exe := filepath.Join(dir, "rdcli.exe")
		_, notes := collectSources(runWithSecretIn{Executable: exe}, exe, other)
		if got := len(notes) == 1 && strings.Contains(notes[0], "已安裝的命令列工具"); got != installed || len(notes) != 1 {
			t.Errorf("%s 已安裝應為 %v：%v", exe, installed, notes)
		}
	}
}
