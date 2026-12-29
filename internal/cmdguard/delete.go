package cmdguard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
)

// 重新建置或安裝就會回來的東西。
var (
	artifactDirs = []string{"node_modules", "dist", "build", "out", "target", "coverage", ".next", ".nuxt", ".cache", ".turbo", ".vite", ".parcel-cache",
		"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", "htmlcov"}
	artifactFile = regexp.MustCompile(`(?i)\.(log|tmp|pyc|pyo|o|obj|coverprofile)$`)
	driveTmp     = regexp.MustCompile(`(?i)^([a-z]:)?[\\/]te?mp[\\/]`)
)

const maxScan = 5000 // 逐一核對建立時間的檔案數上限

// checkRm 回傳能不能直接放行、所有算得出來的目標（有一個算不出來就回空的）、這些位置是不是確定的，以及放行理由。
func checkRm(args []word, c *command, env Env) (ok bool, targets []string, exact bool, why string) {
	flags := true
	ok, exact = true, true
	var reasons []string
	for _, a := range args {
		if flags && a.text == "--" {
			flags = false
			continue
		}
		if flags && strings.HasPrefix(a.text, "-") {
			if a.text == "--no-preserve-root" || !a.static {
				return false, nil, false, ""
			}
			continue
		}
		path := a.text
		products := false // *.log 這種整批都是產物的寫法
		if a.glob {
			// 萬用字元當成「那個資料夾裡的東西」；只有檔名那一段有萬用字元才算得準。
			path = filepath.ToSlash(path)
			cut := strings.LastIndex(path, "/")
			if strings.ContainsAny(path[:max(cut, 0)], "*?[") {
				return false, nil, false, ""
			}
			name := path[cut+1:]
			path = path[:cut+1] + "."
			products = artifactFile.MatchString(name)
		}
		target := ""
		if a.static {
			target = resolvePath(c.dir, path)
		}
		if target == "" {
			return false, nil, false, ""
		}
		targets = append(targets, target)
		exact = exact && (c.certain || isAbs(a.text))
		// 同一道指令先寫出來、用完再刪：舊內容在寫的時候就沒了，刪不刪都一樣，也不受資料夾不確定影響。
		if env.written[fold(target)] {
			reasons = append(reasons, "刪除這道指令自己產生的東西")
			continue
		}
		reason := deletable(target, env)
		if products && reason == "" && !protected(target) && within(target, env.WorkDir) {
			reason = "刪除專案裡可以重新產生的東西"
		}
		// Claude 的工作資料夾會跨指令保留，這裡只知道一定在專案裡；沒有自己 cd 就只信看名字能認的。
		if !c.certain && !isAbs(a.text) && !((products || isArtifact(a.text)) && !strings.Contains(a.text, "..")) {
			reason = ""
		}
		ok = ok && reason != ""
		reasons = append(reasons, reason)
	}
	slices.Sort(reasons)
	return ok && len(targets) > 0, targets, exact, strings.Join(slices.Compact(reasons), "、")
}

func isArtifact(path string) bool {
	for p := path; ; p = filepath.Dir(p) {
		if slices.Contains(artifactDirs, strings.ToLower(filepath.Base(p))) {
			return true
		}
		if filepath.Dir(p) == p {
			return artifactFile.MatchString(path)
		}
	}
}

// deletable 回傳可以直接刪的理由；空字串代表要審查。刪「裡面的東西」和刪整個資料夾用同一套標準。
func deletable(path string, env Env) string {
	if real, err := filepath.EvalSymlinks(path); err == nil && !samePath(real, path) && !within(real, realPath(filepath.Dir(path))) {
		return "" // 連結指到別的地方
	}
	if protected(path) {
		return ""
	}
	if inTemp(path) {
		return "刪除暫存資料夾裡的東西"
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return "刪除這道指令自己產生的東西"
	} else if err != nil {
		return ""
	}
	if env.CreatedAt != nil {
		if at, ok := env.CreatedAt(path); ok && allBornAfter(path, at.Add(-2*time.Second)) {
			return "刪除這個會話自己建立的東西"
		}
	}
	root := gitinfo.Root(env.WorkDir)
	if root == "" || samePath(root, path) || !within(path, root) || hasGit(path) {
		return ""
	}
	st, err := gitinfo.StatePath(root, path)
	switch {
	case err != nil || st.Changed:
		return ""
	case isArtifact(path[len(root):]):
		return "刪除專案裡可以重新產生的東西"
	case st.Tracked && !st.Untracked && !st.Ignored:
		return "刪除專案裡已提交、git 找得回來的檔案"
	case !st.Tracked && !env.TurnStart.IsZero() && allBornAfter(path, env.TurnStart):
		return "刪除這一輪才產生的檔案"
	}
	return ""
}

// protected：不管在哪裡，刪這些都要有人看過。
func protected(path string) bool {
	for p := path; filepath.Dir(p) != p; p = filepath.Dir(p) {
		switch b := strings.ToLower(filepath.Base(p)); b {
		case ".git", ".claude", ".codex", ".ssh", ".gnupg":
			// 會話的 worktree 放在 .claude/worktrees 底下，裡面的檔案照一般專案處理。
			if b == ".claude" && strings.Contains(strings.ToLower(filepath.ToSlash(path)), "/.claude/worktrees/") {
				continue
			}
			return true
		}
	}
	return false
}

func hasGit(path string) bool {
	_, err := os.Lstat(filepath.Join(path, ".git"))
	return err == nil
}

// inTemp：在暫存區底下；暫存區本身不算，別的程式也在用。
func inTemp(path string) bool {
	for _, t := range []string{os.TempDir(), "/tmp"} {
		if within(path, t) && !samePath(path, t) || within(path, realPath(t)) && !samePath(path, realPath(t)) {
			return true
		}
	}
	return driveTmp.MatchString(path)
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func fold(p string) string {
	p = filepath.Clean(p)
	if filepath.Separator == '\\' {
		return strings.ToLower(p)
	}
	return p
}

func samePath(a, b string) bool { return fold(a) == fold(b) }

// within：path 在 dir 裡面，或就是 dir。
func within(path, dir string) bool {
	rel, err := filepath.Rel(fold(dir), fold(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// allBornAfter：path 和裡面每個檔案都是 at 之後才建立的。搬進來的舊檔會保留建立時間，所以不會被當成新的。
func allBornAfter(path string, at time.Time) bool {
	n := 0
	err := filepath.WalkDir(path, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := e.Info()
		if err != nil {
			return err
		}
		if n++; n > maxScan || birthTime(fi).Before(at) {
			return errors.New("old")
		}
		return nil
	})
	return err == nil
}

// describe 用一行說明刪除目標的現況，給審查和使用者參考。
func describe(path string, env Env) string {
	fi, err := os.Lstat(path)
	if err != nil {
		return path + "：現在不存在"
	}
	var parts []string
	if fi.IsDir() {
		entries, _ := os.ReadDir(path)
		names := make([]string, 0, 8)
		for _, e := range entries[:min(len(entries), 8)] {
			names = append(names, e.Name())
		}
		parts = append(parts, fmt.Sprintf("資料夾，第一層有 %d 項（%s）", len(entries), strings.Join(names, "、")))
	} else {
		parts = append(parts, fmt.Sprintf("檔案，%d 位元組", fi.Size()))
	}
	if born := birthTime(fi); !born.IsZero() {
		parts = append(parts, "建立於 "+time.Since(born).Round(time.Minute).String()+" 前")
	}
	if !env.TurnStart.IsZero() {
		if allBornAfter(path, env.TurnStart) {
			parts = append(parts, "全部是這一輪開始後才產生的")
		} else {
			parts = append(parts, "這一輪開始前就有了")
		}
	}
	if env.CreatedAt != nil {
		if _, ok := env.CreatedAt(path); ok {
			parts = append(parts, "這個會話建立過這個位置")
		}
	}
	if hasGit(path) {
		parts = append(parts, "裡面有 .git，是一個 git 專案或工作樹")
	} else if root := gitinfo.Root(filepath.Dir(path)); root != "" {
		if st, err := gitinfo.StatePath(root, path); err == nil {
			switch {
			case st.Changed:
				parts = append(parts, "有還沒提交的修改")
			case st.Tracked && !st.Untracked && !st.Ignored:
				parts = append(parts, "已提交，git 找得回來")
			case st.Ignored && !st.Untracked:
				parts = append(parts, "被 git 忽略，刪了找不回來")
			default:
				parts = append(parts, "沒有加入版本控制，刪了找不回來")
			}
		}
	}
	return path + "：" + strings.Join(parts, "，")
}
