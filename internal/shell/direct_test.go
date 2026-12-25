package shell

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 以測試二進位自己當被執行的指令（helper process 模式），不依賴任何系統指令。
func TestMain(m *testing.M) {
	switch os.Getenv("SHELL_DIRECT_HELPER") {
	case "":
		os.Exit(m.Run())
	case "env":
		fmt.Print(os.Getenv("HELPER_SECRET"))
	case "stdin":
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Printf("got=%q", line)
	case "args":
		fmt.Print(strings.Join(os.Args[1:], "|"))
	case "pwd":
		wd, _ := os.Getwd()
		fmt.Print(wd)
	case "flood":
		fmt.Print(strings.Repeat("x", 10000))
		fmt.Fprint(os.Stderr, strings.Repeat("e", 10000))
	case "exit3":
		os.Exit(3)
	case "spawn":
		// 啟動孫行程（3 秒後寫檔），自己睡很久；逾時終止整棵樹時孫行程不該寫出檔案。
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), "SHELL_DIRECT_HELPER=grandchild")
		_ = c.Start()
		time.Sleep(time.Minute)
	case "grandchild":
		time.Sleep(3 * time.Second)
		_ = os.WriteFile(os.Getenv("HELPER_MARK"), []byte("alive"), 0o600)
	}
	os.Exit(0)
}

func helper(mode string, o DirectOptions) DirectOptions {
	o.Executable = os.Args[0]
	o.Env = append(o.Env, "SHELL_DIRECT_HELPER="+mode)
	return o
}

func TestRunDirectEnvInjection(t *testing.T) {
	res, err := RunDirect(context.Background(), helper("env", DirectOptions{Env: []string{"HELPER_SECRET=hunter2"}}))
	if err != nil || res.Stdout != "hunter2" || res.ExitCode != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestRunDirectStdinAppendsNewline(t *testing.T) {
	res, err := RunDirect(context.Background(), helper("stdin", DirectOptions{Stdin: []byte("hunter2")}))
	if err != nil || res.Stdout != `got="hunter2\n"` {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestRunDirectArgsAreLiteral(t *testing.T) {
	res, err := RunDirect(context.Background(), helper("args", DirectOptions{Args: []string{"; rm -rf ~", "$(whoami)", "a b"}}))
	if err != nil || res.Stdout != "; rm -rf ~|$(whoami)|a b" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestRunDirectWorkdirAndExitCode(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	res, err := RunDirect(context.Background(), helper("pwd", DirectOptions{Dir: dir}))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.EvalSymlinks(res.Stdout); got != dir {
		t.Fatalf("workdir=%q want %q", res.Stdout, dir)
	}
	res, err = RunDirect(context.Background(), helper("exit3", DirectOptions{}))
	if err != nil || res.ExitCode != 3 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestRunDirectTruncatesEachStream(t *testing.T) {
	res, err := RunDirect(context.Background(), helper("flood", DirectOptions{MaxOutput: 100}))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stdout) != 100 || len(res.Stderr) != 100 || !res.StdoutCut || !res.StderrCut {
		t.Fatalf("stdout=%d stderr=%d cut=%v/%v", len(res.Stdout), len(res.Stderr), res.StdoutCut, res.StderrCut)
	}
	if res.ExitCode != 0 {
		t.Fatalf("超出上限不應讓子行程卡住或失敗: %+v", res)
	}
}

func TestRunDirectTimeoutKillsTree(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	start := time.Now()
	res, err := RunDirect(context.Background(), helper("spawn", DirectOptions{
		Env:     []string{"HELPER_MARK=" + mark},
		Timeout: 300 * time.Millisecond,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut {
		t.Fatalf("應標記逾時: %+v", res)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("逾時後沒有及時返回")
	}
	// Windows 的 taskkill 本身要 0.6～1.1 秒，孫行程的延遲要留得比它長。
	time.Sleep(3500 * time.Millisecond) // 孫行程若還活著，這段時間內會寫出標記檔
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("逾時後孫行程仍存活（行程樹沒被清掉）")
	}
}

func TestRunDirectMissingExecutableErrorHasNoEnv(t *testing.T) {
	_, err := RunDirect(context.Background(), DirectOptions{
		Executable: "definitely-not-a-real-binary-xyz",
		Env:        []string{"HELPER_SECRET=hunter2"},
		Stdin:      []byte("hunter2"),
	})
	if err == nil {
		t.Fatal("應回錯誤")
	}
	if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "HELPER_SECRET") {
		t.Fatalf("錯誤文字含密文或環境變數: %v", err)
	}
}

func TestRunDirectRejectsEmptyExecutableAndBadEnv(t *testing.T) {
	if _, err := RunDirect(context.Background(), DirectOptions{}); err == nil {
		t.Fatal("空可執行檔應被拒絕")
	}
	if _, err := RunDirect(context.Background(), DirectOptions{Executable: "x", Env: []string{"NOEQUALS"}}); err == nil {
		t.Fatal("格式錯誤的環境變數應被拒絕")
	}
}
