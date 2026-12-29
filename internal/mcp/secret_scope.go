// 密文核准的「用途」：使用者選「之後不再問」時，涵蓋到哪裡為止。
// 只有看得懂的參數會被放寬；看不懂的原樣留在用途裡，一變就重新問。

package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// netTools 的目的地寫在參數裡，所以參數要算進用途；換主機就是另一個用途。
var netTools = map[string]bool{
	"curl": true, "wget": true, "http": true, "https": true, "xh": true,
	"ssh": true, "scp": true, "sftp": true, "rsync": true, "ftp": true, "telnet": true,
	"nc": true, "ncat": true, "netcat": true, "socat": true, "openssl": true,
}

// scriptHosts 是「第一個參數是檔案時，就只執行那個檔案」的直譯器。
// cmd 與 powershell 不在內：它們會把後面的參數接成指令，檔案沒變也能執行別的東西。
var scriptHosts = map[string]bool{
	"python": true, "py": true, "pypy": true, "node": true, "ruby": true, "perl": true,
	"bash": true, "sh": true, "zsh": true, "dash": true,
}

// approvalScope 回傳用途（比對用）與給使用者看的說明；空字串代表這個指令只能逐次核准。
// ponytail: 腳本引用的其他檔案、~/.curlrc、~/.ssh/config 這類外部設定被改掉時看不出來。
func approvalScope(executable, exePath string, args []string, workdir string) (scope, label string) {
	base := baseName(executable)
	key := []string{exePath}
	if filepath.Base(executable) != executable {
		// 指名路徑的執行檔可能就在 agent 能改的資料夾裡，內容也要算進去。
		sum, err := fileDigest(exePath)
		if err != nil {
			return "", ""
		}
		key = append(key, sum)
	}
	switch {
	case scriptHosts[base] && len(args) > 0 && isFile(inDir(workdir, args[0])):
		script := inDir(workdir, args[0])
		sum, err := fileDigest(script)
		if err != nil {
			return "", ""
		}
		key = append(key, "script", script, sum)
		label = "用 " + base + " 執行 " + filepath.Base(script) + "（參數可以不同；檔案內容改過就會再問）"
	case netTools[base]:
		if base == "curl" && usesCurlConfig(args) {
			return "", "" // 設定檔裡可以改寫網址，內容又不在參數裡
		}
		same, origins := normalizeArgs(args)
		key = append(append(key, "args"), same...)
		label = "用 " + base + " 連到 " + strings.Join(origins, "、") + "（路徑和 JSON 內容可以不同；換主機或選項就會再問）"
		if len(origins) == 0 {
			label = "用 " + base + " 執行同樣的參數（JSON 內容可以不同）"
		}
	case isInterpreter(executable, args) || launchers[base]:
		key = append(key, "any")
		label = "用 " + base + " 執行任何內容，包括把密文送到別的地方"
	default:
		_, origins := normalizeArgs(args)
		key = append(append(key, "any"), origins...)
		label = base + " 的任何參數"
		if len(origins) > 0 {
			label += "（網址限 " + strings.Join(origins, "、") + "）"
		}
	}
	b, _ := json.Marshal(key)
	return string(b), label
}

// normalizeArgs 只放寬兩種參數：http(s) 網址留下主機、JSON 物件或陣列視為資料；其餘原樣保留。
func normalizeArgs(args []string) (same, origins []string) {
	for _, a := range args {
		if u, err := url.Parse(a); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			origin := u.Scheme + "://" + strings.ToLower(u.Host)
			same, origins = append(same, origin), append(origins, origin)
			continue
		}
		if t := strings.TrimSpace(a); (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)) {
			same = append(same, "{json}")
			continue
		}
		same = append(same, a)
	}
	return same, origins
}

func usesCurlConfig(args []string) bool {
	for _, a := range args {
		short := len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.Contains(a, "K")
		if short || strings.HasPrefix(a, "--conf") {
			return true
		}
	}
	return false
}

func inDir(dir, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(dir, name)
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
