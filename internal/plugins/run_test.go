package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// 測試執行檔自己當假 hook：第一個引數是 fake-hook 時不跑測試。
func init() {
	if len(os.Args) < 3 || os.Args[1] != "fake-hook" {
		return
	}
	in, _ := io.ReadAll(os.Stdin)
	switch os.Args[2] {
	case "out": // <結束碼> <stdout> <stderr>
		fmt.Print(os.Args[4])
		fmt.Fprint(os.Stderr, os.Args[5])
		var code int
		_, _ = fmt.Sscan(os.Args[3], &code)
		os.Exit(code)
	case "echo": // 把 stdin、環境變數、工作目錄、引數原樣回報
		wd, _ := os.Getwd()
		inner, _ := json.Marshal(map[string]any{"stdin": json.RawMessage(in), "root": os.Getenv("CLAUDE_PLUGIN_ROOT"),
			"project": os.Getenv("CLAUDE_PROJECT_DIR"), "wd": wd, "args": os.Args[3:]})
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"systemMessage": string(inner)})
	case "long":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"systemMessage": strings.Repeat("字", 10001)})
	case "tree":
		c := exec.Command(os.Args[0], "fake-hook", "late", os.Args[3])
		_ = c.Start()
		time.Sleep(time.Minute)
	case "late":
		time.Sleep(4 * time.Second)
		_ = os.WriteFile(os.Args[3], nil, 0o600)
	}
	os.Exit(0)
}

func fake(args ...string) Hook {
	return Hook{Command: os.Args[0], Args: append([]string{"fake-hook"}, args...), Timeout: 20 * time.Second}
}

// 規格「Hook output handling」的輸出對應表。
func TestRunOutputMapping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, code, stdout, stderr string
		want                       []string // 訊息必須包含；空＝不顯示
		fails                      bool
	}{
		{"message", "0", `{"systemMessage":"Use something"}`, "", []string{"Use something"}, false},
		{"plain", "0", "plain text", "", nil, false},
		{"empty", "0", "", "", nil, false},
		{"no-message", "0", `{"continue":true}`, "", nil, false},
		{"block-json", "0", `{"decision":"block","reason":"secret found"}`, "", []string{"已經送出", "secret found"}, false},
		{"block-exit", "2", "", "secret found", []string{"已經送出", "secret found"}, false},
		{"missing-script", "2", "", "can't open file 'x.py': No such file", nil, true},
		{"crash", "1", "", "traceback", nil, true},
		{"bad-json", "0", `{"systemMessage":`, "", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Run(context.Background(), Plugin{Root: t.TempDir()}, fake("out", tc.code, tc.stdout, tc.stderr), Input{Cwd: t.TempDir(), Prompt: "x"})
			if (err != nil) != tc.fails || (len(tc.want) == 0) != (got == "") {
				t.Fatalf("got=%q err=%v", got, err)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Fatalf("got=%q，應含 %q", got, w)
				}
			}
			if tc.name == "message" && got != "Use something" {
				t.Fatalf("got=%q", got)
			}
			if err != nil && tc.stderr != "" && strings.Contains(err.Error(), tc.stderr) {
				t.Fatalf("錯誤會進日誌，不可帶 stderr 內容: %v", err)
			}
		})
	}
}

func TestRunPassesClaudeCompatibleInput(t *testing.T) {
	t.Parallel()
	root, cwd := t.TempDir(), t.TempDir()
	prompt := "say \"hi\"\n幫我 & | %PATH% $(x) ${CLAUDE_PLUGIN_ROOT}"
	msg, err := Run(context.Background(), Plugin{Root: root}, fake("echo", "${CLAUDE_PLUGIN_ROOT}/a.py", "${CLAUDE_PROJECT_DIR}", "; rm -rf ~"),
		Input{SessionID: "s1", Cwd: cwd, PermissionMode: "acceptEdits", Prompt: prompt})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Stdin             map[string]string
		Root, Project, Wd string
		Args              []string
	}
	if err := json.Unmarshal([]byte(msg), &got); err != nil {
		t.Fatalf("%v: %q", err, msg)
	}
	want := map[string]string{"session_id": "s1", "transcript_path": "", "cwd": cwd, "permission_mode": "acceptEdits",
		"hook_event_name": "UserPromptSubmit", "prompt": prompt}
	if len(got.Stdin) != len(want) {
		t.Fatalf("stdin=%v", got.Stdin)
	}
	for k, v := range want {
		if actual, ok := got.Stdin[k]; !ok || actual != v {
			t.Errorf("%s=%q，應為 %q", k, actual, v)
		}
	}
	a, _ := os.Stat(got.Wd)
	b, _ := os.Stat(cwd)
	if got.Root != root || got.Project != cwd || !os.SameFile(a, b) {
		t.Errorf("root=%q project=%q wd=%q", got.Root, got.Project, got.Wd)
	}
	if len(got.Args) != 3 || got.Args[0] != root+"/a.py" || got.Args[1] != cwd || got.Args[2] != "; rm -rf ~" {
		t.Errorf("args=%q", got.Args)
	}
}

func TestRunLimitsMessageLength(t *testing.T) {
	t.Parallel()
	msg, err := Run(context.Background(), Plugin{Root: t.TempDir()}, fake("long"), Input{Cwd: t.TempDir()})
	if err != nil || utf8.RuneCountInString(msg) != 10000 {
		t.Fatalf("長度=%d err=%v", utf8.RuneCountInString(msg), err)
	}
}

func TestRunTimeoutKillsTree(t *testing.T) {
	t.Parallel()
	mark := filepath.Join(t.TempDir(), "mark")
	h := fake("tree", mark)
	h.Timeout = time.Second
	start := time.Now()
	msg, err := Run(context.Background(), Plugin{Root: t.TempDir()}, h, Input{Cwd: t.TempDir()})
	if err == nil || msg != "" || time.Since(start) > 10*time.Second {
		t.Fatalf("msg=%q err=%v 花了 %v", msg, err, time.Since(start))
	}
	time.Sleep(5 * time.Second)
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("逾時後子程序仍活著")
	}
}

func TestRunMissingExecutable(t *testing.T) {
	t.Parallel()
	if msg, err := Run(context.Background(), Plugin{Root: t.TempDir()}, Hook{Command: "no-such-binary-xyz", Timeout: time.Second}, Input{Cwd: t.TempDir()}); err == nil || msg != "" {
		t.Fatalf("msg=%q err=%v", msg, err)
	}
}
