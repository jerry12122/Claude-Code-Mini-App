package cmdguard

import (
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// curl 旗標白名單：值為真代表後面接一個參數。沒列到的一律交給審查。
var (
	curlRead = map[string]bool{
		"-s": false, "-S": false, "-L": false, "-f": false, "-k": false, "-i": false, "-I": false, "-v": false, "-N": false, "-g": false, "-G": false, "-O": false,
		"-4": false, "-6": false, "-V": false, "-h": false, "-#": false, "-w": true, "-m": true, "-o": true, "-H": true, "-A": true, "-e": true, "-r": true, "-X": true, "-D": true,
		"--silent": false, "--show-error": false, "--location": false, "--fail": false, "--fail-with-body": false, "--insecure": false, "--include": false,
		"--head": false, "--verbose": false, "--no-buffer": false, "--globoff": false, "--get": false, "--remote-name": false, "--compressed": false, "--version": false,
		"--help": false, "--http1.1": false, "--http2": false, "--ipv4": false, "--ipv6": false, "--ssl-no-revoke": false, "--retry-all-errors": false, "--retry-connrefused": false,
		"--create-dirs": false, "--no-progress-meter": false, "--progress-bar": false,
		"--write-out": true, "--max-time": true, "--connect-timeout": true, "--output": true, "--header": true, "--user-agent": true, "--referer": true,
		"--range": true, "--request": true, "--dump-header": true, "--retry": true, "--retry-delay": true, "--retry-max-time": true, "--max-redirs": true, "--url": true,
	}
	// curlLocal 只在全部連到本機時接受：送資料給自己電腦上的服務不算送出去。
	curlLocal = map[string]bool{
		"-d": true, "-F": true, "-b": true, "-u": true, "-T": true,
		"--data": true, "--data-raw": true, "--data-binary": true, "--data-urlencode": true, "--data-ascii": true, "--json": true, "--form": true, "--form-string": true,
		"--cookie": true, "--user": true, "--upload-file": true,
	}
	plainHeader = regexp.MustCompile(`(?i)^(accept|accept-language|accept-encoding|content-type|user-agent|referer|range|cache-control|pragma|if-none-match|if-modified-since|origin)\s*:`)
	loopbackRe  = regexp.MustCompile(`(?i)^(https?://)?(localhost|127(\.\d{1,3}){3}|\[::1\])([:/?#]|$)`)
	secretish   = regexp.MustCompile(`[A-Za-z0-9_\-+=]{24,}`)
	// dataFile 是存下來也不會被直接執行的檔案類型。
	dataFile = regexp.MustCompile(`(?i)\.(json|jsonl|html?|txt|md|xml|csv|tsv|ya?ml|css|png|jpe?g|gif|webp|svg|ico|pdf|log|out|headers?|body|zip|gz|tgz|woff2?|ttf|mp3|wav|mp4)$`)
)

const maxPlainURL = 300

// checkCurl 回傳能不能直接放行、是不是全部連到本機，以及放行理由。
func checkCurl(args []word, c *command, env Env) (ok, local bool, why string) {
	var urls []word
	var needLocal, info bool
	outputs := slices.Clone(c.writes)
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a.text, "-") || a.text == "-" {
			urls = append(urls, a)
			continue
		}
		flags, value := splitFlags(a)
		for n, flag := range flags {
			takes, known := curlRead[flag]
			if !known {
				if takes, known = curlLocal[flag]; !known {
					return false, false, ""
				}
				needLocal = true
			}
			if !takes {
				info = info || slices.Contains([]string{"-V", "-h", "--version", "--help"}, flag)
				if flag == "-O" || flag == "--remote-name" {
					outputs = append(outputs, word{text: "remote-name", static: false})
				}
				continue
			}
			v := value
			if n < len(flags)-1 {
				return false, false, "" // splitFlags 保證帶值的在最後
			}
			if v == nil {
				if i++; i >= len(args) {
					return false, false, ""
				}
				v = &args[i]
			}
			switch flag {
			case "-o", "--output", "-D", "--dump-header":
				outputs = append(outputs, *v)
			case "-H", "--header":
				needLocal = needLocal || !v.static || !plainHeader.MatchString(v.text)
			case "-X", "--request":
				needLocal = needLocal || !v.static || !slices.Contains([]string{"GET", "HEAD", "OPTIONS"}, strings.ToUpper(v.text))
			case "-A", "-e", "--user-agent", "--referer":
				needLocal = needLocal || !v.static || secretish.MatchString(v.text)
			case "--url":
				urls = append(urls, *v)
			}
		}
	}
	for _, o := range outputs {
		if !harmlessOutput(o, c, env) {
			return false, false, ""
		}
	}
	if len(urls) == 0 {
		return info, true, "查 curl 自己的說明"
	}
	local = true
	for _, u := range urls {
		local = local && isLoopback(u)
	}
	if local {
		return true, true, "連到這台電腦自己的服務"
	}
	if needLocal {
		return false, false, ""
	}
	for _, u := range urls {
		if !isLoopback(u) && !plainRead(u) {
			return false, false, ""
		}
	}
	return true, false, "讀取網頁或公開資料，沒有送出東西"
}

// splitFlags 拆開 -sSLo file、-ofile、--max-time=5；value 為 nil 代表值在下一個參數。
func splitFlags(a word) (flags []string, value *word) {
	if strings.HasPrefix(a.text, "--") {
		return []string{a.text}, nil // curl 不支援 --flag=value，這種寫法會落到不認得
	}
	for i := 1; i < len(a.text); i++ {
		flag := "-" + a.text[i:i+1]
		flags = append(flags, flag)
		if curlRead[flag] || curlLocal[flag] {
			if rest := a.text[i+1:]; rest != "" {
				value = &word{text: rest, static: a.static}
			}
			return flags, value
		}
	}
	return flags, nil
}

func isLoopback(u word) bool {
	m := loopbackRe.FindString(u.text)
	if m == "" {
		return false
	}
	if u.static {
		p, err := url.Parse(withScheme(u.text))
		if err != nil || p.User != nil {
			return false
		}
		ip := net.ParseIP(p.Hostname())
		return strings.EqualFold(p.Hostname(), "localhost") || ip != nil && ip.IsLoopback()
	}
	// 只有連接埠、路徑或查詢字串是變數時，還是連到本機；帳號寫法（127.0.0.1:x@別處）不算。
	return !strings.Contains(u.text, "@")
}

func withScheme(s string) string {
	if strings.Contains(s, "://") {
		return s
	}
	return "http://" + s
}

// plainRead：網址完整可見、不長，也沒有夾帶像金鑰的長字串。
func plainRead(u word) bool {
	if !u.static || len(u.text) > maxPlainURL {
		return false
	}
	p, err := url.Parse(withScheme(u.text))
	if err != nil || p.Host == "" || p.User != nil || p.Scheme != "http" && p.Scheme != "https" {
		return false
	}
	for _, s := range secretish.FindAllString(p.EscapedPath()+" "+p.RawQuery+" "+p.Host, -1) {
		if strings.ContainsAny(s, "0123456789") && strings.ContainsAny(strings.ToLower(s), "abcdefghijklmnopqrstuvwxyz") {
			return false
		}
	}
	return true
}

// harmlessOutput：存檔的位置在專案或暫存區，而且不是會被執行或改到設定的檔案。
func harmlessOutput(o word, c *command, env Env) bool {
	if o.static && slices.Contains([]string{"/dev/null", "-", "NUL", "nul", "/dev/stdout", "/dev/stderr"}, o.text) {
		return true
	}
	if o.glob {
		return false
	}
	if !dataFile.MatchString(o.text) {
		// 暫存區裡沒有副檔名的檔案（/tmp/h）也是資料；要拿去執行會被 runsInput 擋下。
		return o.static && filepath.Ext(o.text) == "" && inTemp(resolvePath(c.dir, o.text))
	}
	if !o.static { // 位置算不出來，但至少在本機暫存或目前資料夾，而且是資料檔
		return !strings.Contains(o.text, "..") && !isAbs(o.text)
	}
	path := resolvePath(c.dir, o.text)
	return path != "" && !protected(path) && (inTemp(path) || within(path, env.WorkDir)) && filepath.Base(path) != "package.json"
}
