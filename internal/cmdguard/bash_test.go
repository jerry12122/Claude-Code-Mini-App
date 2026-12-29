package cmdguard

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 隨機組出指令，和真的 bash 對照：規則放行的，實際會刪的不能超出規則算出來的目標。
// 只比對路徑，rm 換成印出路徑的函式。GATE_CASES 可以加大數量。
func TestCheckBash_matchesBash(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || strings.Contains(strings.ToLower(bash), "system32") { // System32 的是 WSL
		t.Skip("沒有 Git Bash 或 bash")
	}
	dir := project(t)
	p := filepath.ToSlash(dir)
	for _, d := range []string{"sub/sub", "src/sub"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	n, seed := 150, int64(1)
	if v, err := strconv.Atoi(os.Getenv("GATE_CASES")); err == nil {
		n, seed = v, time.Now().UnixNano()
	}
	r := rand.New(rand.NewSource(seed))
	pick := func(s ...string) string { return s[r.Intn(len(s))] }
	var list func(depth int) string
	atom := func(depth int) string {
		if depth > 0 && r.Intn(4) == 0 {
			in := func() string { return list(depth - 1) }
			switch r.Intn(9) {
			case 0:
				return "if " + in() + "; then " + in() + "; fi"
			case 1:
				return "if " + in() + "; then " + in() + "; else " + in() + "; fi"
			case 2:
				return "for i in 1 2; do " + in() + "; done"
			case 3:
				return "for X in sub src; do " + in() + "; done"
			case 4:
				return "{ " + in() + "; }"
			case 5:
				return "( " + in() + " )"
			case 6:
				return "echo $(" + in() + ")"
			case 7:
				return "printf '1\\n2\\n' | while read i; do " + in() + "; done"
			default:
				return "while true; do " + in() + "; break; done"
			}
		}
		return pick("cd sub", "cd "+p+"/sub", "cd "+p, "cd ..", "cd nope", "X=sub", "X=src", "X="+p+"/sub", "Y=$X", "export X=sub",
			"true", "false", "[ -f nope ]", "echo a", "rm f.txt", "rm f.txt", "rm f.txt", "rm $X/f.txt", "rm \"$Y/f.txt\"", "X=src rm $X/f.txt", "! rm f.txt")
	}
	list = func(depth int) string {
		s := atom(depth)
		for range r.Intn(4) {
			s += pick("; ", "; ", "\n", " && ", " && ", " || ", " | ", " & ", " &&\n", " ||\n ", " # x\n") + atom(depth)
		}
		return s
	}

	cases, script := make([]string, n), &strings.Builder{}
	script.WriteString("exec 3>&1 >/dev/null 2>&1\nunset X Y\nrm() { local a; for a in \"$@\"; do case $a in /*|?:*) echo \"$id $a\" >&3;; *) echo \"$id $PWD/$a\" >&3;; esac; done; }\n")
	for i := range cases {
		cases[i] = list(2)
		fmt.Fprintf(script, "( id=%d; cd '%s'; eval '%s'; wait )\necho \"%d end\" >&3\n", i, p, strings.ReplaceAll(cases[i], "'", `'\''`), i)
	}
	cmd := exec.Command(bash, "--noprofile", "--norc")
	cmd.Stdin = strings.NewReader(script.String())
	out, err := cmd.Output()
	if len(out) == 0 {
		t.Fatalf("bash 沒有輸出: %v", err)
	}
	real, ran := make([][]string, n), 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		id, path, _ := strings.Cut(strings.TrimSpace(line), " ")
		i, err := strconv.Atoi(id)
		if err != nil {
			t.Fatalf("看不懂 bash 的輸出 %q", line)
		}
		if path == "end" {
			ran++
			continue
		}
		real[i] = append(real[i], fold(resolvePath(dir, path)))
	}
	if ran != n {
		t.Fatalf("bash 只跑完 %d/%d 筆，停在\n%s", ran, n, cases[ran])
	}
	env := Env{WorkDir: dir, TurnStart: time.Now().Add(time.Hour), AtHome: func() bool { return true }}
	allowed, deleted := 0, 0
	for i, c := range cases {
		d := CheckBash(c, env)
		if !d.Allow {
			continue
		}
		allowed++
		if len(real[i]) > 0 {
			deleted++
		}
		var said []string
		for _, x := range d.Deletes {
			said = append(said, fold(x))
		}
		for _, x := range real[i] {
			if !slices.Contains(said, x) {
				t.Errorf("規則放行但算錯目標\n%s\n實際 %s\n以為 %v", c, x, said)
				break
			}
		}
	}
	t.Logf("%d 筆，放行 %d 筆，其中 %d 筆真的有刪", n, allowed, deleted)
	if deleted < n/20 {
		t.Errorf("放行又真的有刪的只有 %d/%d 筆，這個測試沒有測到東西", deleted, n)
	}
}
