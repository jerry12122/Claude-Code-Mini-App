package cmdguard

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// Env 是判斷時需要知道的現況。
type Env struct {
	WorkDir   string
	TurnStart time.Time
	// CreatedAt 回傳 path（或包住它的資料夾）是不是這個會話自己建立的，以及建立時間；nil 代表沒有紀錄。
	CreatedAt func(path string) (time.Time, bool)
	// AtHome 回傳指令是不是確定從 WorkDir 開始；nil 代表不確定。
	AtHome func() bool

	written map[string]bool // 同一道指令前面用 > 寫出來的檔案
}

// Decision 是第一關的結論。Allow 為假不代表危險，只代表規則看不懂，要交給審查。
type Decision struct {
	Kind    string // "delete"、"network"，或空字串代表不是這裡管的指令
	Allow   bool
	Why     string
	Facts   []string // 給審查看的現況
	Deletes []string // 算得出來的刪除目標
	Sure    bool     // Deletes 涵蓋這道指令的所有刪除
}

// dangerRe 找出指令裡每個像程式名稱的字，用來確認解析器沒有漏看。
var (
	tokenRe = regexp.MustCompile(`[A-Za-z0-9_.\-/\\:~$]+`)
	danger  = map[string]string{
		"rm": "delete", "unlink": "delete", "shred": "delete", "rimraf": "delete", "remove-item": "delete", "ri": "delete", "del": "delete",
		"curl": "network", "wget": "network", "invoke-webrequest": "network", "iwr": "network", "invoke-restmethod": "network", "irm": "network",
	}
	// opaque 會改變檔案位置或指令意義，後面的刪除目標就不可信。
	opaque = []string{"mv", "ln", "eval", "source", ".", "alias", "trap", "mount", "subst", "mklink", "function", "exec", "sudo"}
)

func countDanger(s string) (n int, kind string) {
	for _, t := range tokenRe.FindAllString(s, -1) {
		if k := danger[program(t)]; k != "" {
			n++
			if kind == "" || k == "delete" {
				kind = k
			}
		}
	}
	return n, kind
}

// CheckBash 是第一關：每個 rm、curl 都看得懂而且無害才放行。
func CheckBash(cmd string, env Env) Decision {
	total, kind := countDanger(cmd)
	d := Decision{Kind: kind}
	if total == 0 {
		return d
	}
	sc := parseShell(cmd, env.WorkDir, env.AtHome != nil && env.AtHome(), shellVars(), resolvePath, isDir)
	ignored := 0
	for _, text := range sc.comments {
		n, _ := countDanger(text)
		ignored += n
	}
	env.written = map[string]bool{}
	seen, allow, onlyDeletes := map[int]bool{}, sc.ok, true
	var why []string
	remote := false
	for _, c := range sc.commands {
		for _, w := range c.writes {
			if p := resolvePath(c.dir, w.text); c.always && w.static && !w.glob && !w.append && p != "" {
				env.written[fold(p)] = true
			}
		}
		args := c.args()
		if len(args) == 0 {
			continue
		}
		head := program(args[0].text)
		switch head {
		case "rm":
			seen[c.pos] = true
			ok, targets, exact, note := checkRm(args[1:], c, env)
			allow = allow && ok
			onlyDeletes = onlyDeletes && exact && len(targets) > 0
			d.Deletes = append(d.Deletes, targets...)
			for _, t := range targets {
				fact := describe(t, env)
				if !exact {
					fact = "（相對路徑，以專案資料夾推算，不一定準）" + fact
				}
				if !slices.Contains(d.Facts, fact) {
					d.Facts = append(d.Facts, fact)
				}
			}
			why = append(why, note)
		case "curl":
			seen[c.pos] = true
			ok, local, note := checkCurl(args[1:], c, env)
			allow, remote = allow && ok, remote || !local
			why = append(why, note)
		default:
			if danger[head] != "" {
				seen[c.pos] = true
				allow = false
			}
			if slices.Contains(opaque, head) {
				allow, onlyDeletes = false, false
			}
		}
	}
	if remote && allow {
		for _, c := range sc.commands {
			if runsInput(c.args()) {
				allow = false
				d.Facts = append(d.Facts, "同一道指令裡有會執行外來內容的程式")
			}
		}
	}
	if len(seen) != total-ignored {
		allow, onlyDeletes = false, false // 有藏在別的指令、heredoc 或字串裡的
	}
	d.Allow = allow
	d.Sure = sc.ok && onlyDeletes && len(d.Deletes) > 0
	slices.Sort(why)
	d.Why = strings.Join(slices.Compact(why), "；")
	return d
}

var absPathRe = regexp.MustCompile(`(?i)[a-z]:[\\/][^\s"'|;,)]+`)

// CheckPowerShell 不解析語法，刪除與連線一律交給審查，只附上看得到的路徑現況。
// ponytail: 這台機器上 PowerShell 的刪除很少，常用到再比照 Bash 寫規則。
func CheckPowerShell(cmd string, env Env) Decision {
	_, kind := countDanger(cmd)
	d := Decision{Kind: kind}
	if kind == "delete" {
		for _, p := range absPathRe.FindAllString(cmd, 10) {
			d.Facts = append(d.Facts, describe(filepath.Clean(p), env))
		}
	}
	return d
}

// 使用者的大資料夾，不能因為刪了裡面一樣東西就整個放行。
var libraries = []string{"desktop", "documents", "downloads", "music", "onedrive", "pictures", "videos"}

// TurnDirs 是「這一輪不再問」可以涵蓋的資料夾；範圍大到等於沒有限制時不提供。
func (d Decision) TurnDirs() []string {
	if !d.Sure {
		return nil
	}
	home, _ := os.UserHomeDir()
	var dirs []string
	for _, t := range d.Deletes {
		dir := filepath.Dir(t)
		if protected(t) || filepath.Dir(dir) == dir || within(home, dir) || hasGit(dir) ||
			samePath(filepath.Dir(dir), home) && slices.Contains(libraries, strings.ToLower(filepath.Base(dir))) {
			return nil
		}
		if !slices.ContainsFunc(dirs, func(o string) bool { return samePath(o, dir) }) {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// CoveredBy 判斷這次刪除是不是都在使用者已經同意的資料夾裡面。
func (d Decision) CoveredBy(dirs []string) bool {
	return d.Sure && !slices.ContainsFunc(d.Deletes, func(t string) bool {
		return protected(t) || !slices.ContainsFunc(dirs, func(dir string) bool { return within(t, dir) && !samePath(t, dir) })
	})
}

func shellVars() map[string]string {
	home, _ := os.UserHomeDir()
	tmp := os.TempDir()
	return map[string]string{"HOME": home, "USERPROFILE": home, "TMPDIR": tmp, "TEMP": tmp, "TMP": tmp, "RANDOM": "0", "SECONDS": "0"}
}

// resolvePath 把 shell 裡的路徑換成本機路徑；dir 未知而 path 是相對路徑時回空字串。
func resolvePath(dir, path string) string {
	if path == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		path = strings.ReplaceAll(path, `\`, "/")
		switch {
		case path == "/tmp" || strings.HasPrefix(path, "/tmp/"): // Git Bash 把 /tmp 對到使用者的暫存資料夾
			if strings.Contains(path, "..") {
				return "" // 往上走就離開對應的位置了
			}
			path = os.TempDir() + path[len("/tmp"):]
		case len(path) >= 2 && path[0] == '/' && isAlnum(rune(path[1])) && (len(path) == 2 || path[2] == '/'):
			path = path[1:2] + ":/" + strings.TrimPrefix(path[2:], "/")
		case strings.HasPrefix(path, "/") || len(path) >= 2 && path[1] == ':' && !filepath.IsAbs(path):
			return "" // Git 安裝目錄底下，或 C:foo 這種跟著磁碟目前位置走的寫法
		}
	}
	if !filepath.IsAbs(path) {
		if dir == "" {
			return ""
		}
		path = filepath.Join(dir, path)
	}
	return filepath.Clean(path)
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// runsInput：這個程式會不會把別處來的內容當程式碼執行。
func runsInput(args []word) bool {
	if len(args) == 0 {
		return false
	}
	head := strings.TrimRight(program(args[0].text), "0123456789.")
	switch head {
	case "sh", "bash", "zsh", "dash", "ksh", "eval", "source", "", "exec", "iex", "pwsh", "powershell", "cmd", "xargs", "env", "ruby", "php", "deno", "bun", "npx", "tee":
		return true
	case "python", "py", "node", "perl":
		// 自己寫在參數裡的小程式拿來整理輸出很常見，只擋會再執行別的東西的。
		for i, a := range args[1:] {
			switch a.text {
			case "-c", "-e", "-p", "-pe", "-ne":
				if i+2 >= len(args) {
					return true
				}
				code := args[i+2]
				return !code.static || execRe.MatchString(code.text)
			case "-m":
				return i+2 >= len(args) || args[i+2].text != "json.tool"
			}
		}
		return true
	}
	return false
}

var execRe = regexp.MustCompile(`\b(exec|eval|compile|system|popen|subprocess|child_process|spawn\w*|__import__|Function|require|pickle|marshal)\b`)
