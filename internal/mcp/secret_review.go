package mcp

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/cmdguard"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

const (
	maxReviewFiles = 15
	maxReviewBytes = 80_000
)

var (
	// 只附原始碼。設定檔、.env、資料檔可能有別的機密，只告訴審查「有提到、沒有附上」。
	sourceExt  = regexp.MustCompile(`(?i)\.(py|js|mjs|cjs|ts|mts|sh|bash|ps1|psm1|rb|pl|php|bat|cmd)$`)
	sourceRef  = regexp.MustCompile(`(?i)[\w./\\:~-]+\.(?:py|js|mjs|cjs|ts|mts|sh|bash|ps1|psm1|rb|pl|php|bat|cmd)\b`)
	pyImport   = regexp.MustCompile(`(?m)^\s*(?:from\s+([.\w]+)\s+import\s+([\w, ]+)|import\s+([\w., ]+))`)
	jsImport   = regexp.MustCompile(`(?:require\(|from|import\(?)\s*['"](\.{1,2}/[^'"]+)['"]`)
	taskFiles  = map[string][]string{"npm": {"package.json"}, "pnpm": {"package.json"}, "yarn": {"package.json"}, "make": {"Makefile", "makefile"}, "just": {"justfile"}}
	jsSuffixes = []string{"", ".js", ".mjs", ".cjs", ".ts", "/index.js", "/index.ts"}
)

// reviewSecret 請獨立審查看這個用密文的指令。放行回 true；否則回要顯示在核准卡上的說明，nil 代表沒開審查。
func (d *deps) reviewSecret(ctx context.Context, in runWithSecretIn, exePath, workdir string) (bool, *agent.PermissionReview) {
	if !ws.ReviewEnabled(d.db) {
		return false, nil
	}
	if ws.SecretRefused(in.SecretID) {
		return false, &agent.PermissionReview{Reason: "你剛才拒絕過用這份密文的指令，所以這次也請你決定。"}
	}
	subject := secretSubject(in, exePath, workdir)
	key := sha256.Sum256([]byte(subject.String()))
	if _, ok := d.reviewed.Load(key); ok {
		return true, nil // 指令和每個檔案都跟上次審查通過時一樣
	}
	subject.Request, subject.Purpose = ws.ReviewContext(d.db, in.SessionID), in.Description
	review := d.review
	if review == nil {
		review = func(ctx context.Context, s cmdguard.Subject) cmdguard.Verdict {
			var account *agent.Account
			if sess, err := d.db.GetSession(in.SessionID); err == nil {
				account = ws.ReviewAccount(sess)
			}
			return ws.ReviewRisk(ctx, account, s)
		}
	}
	v := review(ctx, subject)
	if v.Allow && sha256.Sum256([]byte(secretSubject(in, exePath, workdir).String())) != key {
		v = cmdguard.Verdict{Summary: v.Summary, Reason: "審查的這幾秒內檔案又被改過，所以請你決定。"}
	}
	if !v.Allow {
		return false, &agent.PermissionReview{Summary: v.Summary, Reason: v.Reason}
	}
	d.reviewed.Store(key, true)
	return true, nil
}

func secretSubject(in runWithSecretIn, exePath, workdir string) cmdguard.Subject {
	how := "標準輸入"
	if in.EnvVar != "" {
		how = "環境變數 " + in.EnvVar
	}
	facts := []string{"密文名稱：" + in.SecretID + "，以" + how + "交給程式（這裡看不到密文的內容）", "執行檔的實際位置：" + exePath}
	if info, ok := ws.SecretVault().Info(in.SecretID); ok && info.Description != "" {
		facts = append(facts, "當初向使用者要這份密文時寫的用途："+info.Description)
	}
	// 參數裡常有公開金鑰之類的長字串，審查分不出來，會以為密碼寫在指令裡。
	if args := strings.Join(in.Args, "\n"); ws.SecretVault().Redact(args) == args {
		facts = append(facts, "伺服器比對過：參數裡沒有密文本身，看起來像金鑰的字串不是這份密文")
	}
	files, notes := collectSources(in, exePath, workdir)
	return cmdguard.Subject{Kind: "secret", WorkDir: workdir, Tool: "用密文執行（不經 shell，參數原樣傳入）",
		Content: strings.Join(append([]string{in.Executable}, in.Args...), "\n"), Facts: append(facts, notes...), Files: files}
}

// collectSources 收集會被執行的原始碼：參數指到的腳本，加上它們引用的本機檔案。沒附上的都要寫明，審查才不會以為看完了。
// ponytail: 靠字面找引用，動態組出來的檔名找不到；審查看得到那行組字串的程式碼。
func collectSources(in runWithSecretIn, exePath, workdir string) (files []cmdguard.File, notes []string) {
	var queue []string
	add := func(dir, name string) bool {
		p := inDir(dir, name)
		if !isFile(p) {
			return false
		}
		if !slices.Contains(queue, p) {
			queue = append(queue, p)
		}
		return true
	}
	if sourceExt.MatchString(exePath) {
		add(workdir, exePath)
	} else if inPath(exePath) {
		notes = append(notes, "執行檔是這台電腦已安裝的命令列工具（在 PATH 裡）")
	} else {
		notes = append(notes, "執行檔不是已安裝的程式，看不到它的內容："+exePath)
	}
	for _, name := range taskFiles[baseName(in.Executable)] {
		add(workdir, name)
	}
	for i, a := range in.Args {
		if i > 0 && in.Args[i-1] == "-m" {
			module := strings.ReplaceAll(a, ".", "/")
			_ = add(workdir, module+".py") || add(workdir, module+"/__main__.py")
			add(workdir, module+"/__init__.py")
		}
		for _, ref := range sourceRef.FindAllString(a, -1) {
			add(workdir, ref)
		}
		if p := inDir(workdir, a); !sourceExt.MatchString(a) && isFile(p) {
			notes = append(notes, "參數提到的檔案，內容沒有附上："+p)
		}
	}
	total := 0
	for i := 0; i < len(queue); i++ {
		path := queue[i]
		st, err := os.Stat(path)
		if err != nil || len(files) >= maxReviewFiles || total+int(st.Size()) > maxReviewBytes {
			notes = append(notes, "會用到的原始碼，但太多或太大沒有附上："+path)
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			notes = append(notes, "會用到的原始碼，但讀不到："+path)
			continue
		}
		total += len(b)
		text, dir := string(b), filepath.Dir(path)
		files = append(files, cmdguard.File{Path: path, Text: text})
		for _, ref := range sourceRef.FindAllString(text, -1) {
			_ = add(dir, ref) || add(workdir, ref)
		}
		for _, m := range jsImport.FindAllStringSubmatch(text, -1) {
			if !slices.ContainsFunc(jsSuffixes, func(s string) bool { return add(dir, m[1]+s) }) {
				notes = append(notes, filepath.Base(path)+" 引用了找不到的檔案："+m[1])
			}
		}
		if strings.EqualFold(filepath.Ext(path), ".py") {
			for _, m := range pyImport.FindAllStringSubmatch(text, -1) {
				addPython(add, dir, workdir, m)
			}
		}
	}
	return files, notes
}

// inPath 看執行檔是不是放在 PATH 的資料夾裡，也就是使用者平常就能直接打名稱執行的工具。
func inPath(exePath string) bool {
	dir, err := os.Stat(filepath.Dir(exePath))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(filepath.SplitList(os.Getenv("PATH")), func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && filepath.IsAbs(p) && os.SameFile(dir, st)
	})
}

// addPython 把 import 換成本機檔案；找不到的當成標準庫或安裝的套件。
func addPython(add func(dir, name string) bool, dir, workdir string, m []string) {
	names := strings.Split(m[3], ",")
	if m[1] != "" {
		names = []string{m[1]}
		for _, n := range strings.Split(m[2], ",") { // from 套件 import 模組
			names = append(names, strings.TrimRight(m[1], ".")+"."+strings.TrimSpace(n))
		}
	}
	for _, n := range names {
		n, _, _ = strings.Cut(strings.TrimSpace(n), " ") // import a as b
		n = strings.ReplaceAll(strings.Trim(n, "."), ".", "/")
		if n == "" {
			continue
		}
		for _, base := range []string{dir, filepath.Dir(dir), workdir} {
			if add(base, n+".py") || add(base, n+"/__init__.py") {
				break
			}
		}
	}
}
