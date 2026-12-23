// Package autostart 處理 Windows 桌面版開機啟動：命令列組裝、狀態判斷與登錄檔讀寫。
// 登錄檔是唯一真實狀態，不另存 DB 或 config.yaml。
package autostart

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	// FlagAutostart 是開機啟動時帶的參數；有它時主視窗縮在系統匣。
	FlagAutostart = "--autostart"
	// FlagWorkDir 是便攜版在「設定檔不在 exe 旁」時寫入的工作目錄參數。
	FlagWorkDir = "--workdir"
	// DefaultValueName 是正式安裝／便攜版共用的 Run 值名稱。
	DefaultValueName = "ClaudeMiniApp"
	// DefaultRunKey 是目前使用者的開機執行值。
	DefaultRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	// DefaultApprovedKey 是工作管理員／設定用來停用啟動項目的位置。
	DefaultApprovedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

// ErrEphemeralExe 表示目前執行檔是 go run 之類的暫存檔，不能寫進開機項目。
var ErrEphemeralExe = errors.New("開發用的暫存執行檔不能設成開機啟動，請改用安裝版或便攜版")

// Launch 是從命令列解析出的啟動選項。
type Launch struct {
	Autostart bool
	WorkDir   string
}

// Command 是寫進 Run 值的內容。
type Command struct {
	Exe     string
	WorkDir string
}

// BuildCommand 組出 Run 值：一律加上 --autostart；有工作目錄時再加 --workdir。
// 路徑含空白或中文時會加上引號，與 CommandLineToArgvW 規則相容。
func BuildCommand(exe, workDir string) (string, error) {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return "", errors.New("執行檔路徑是空的")
	}
	if !filepath.IsAbs(exe) {
		return "", fmt.Errorf("執行檔路徑必須是絕對路徑: %s", exe)
	}
	parts := []string{quoteWindowsArgAlways(exe), FlagAutostart}
	workDir = strings.TrimSpace(workDir)
	if workDir != "" {
		if !filepath.IsAbs(workDir) {
			return "", fmt.Errorf("工作目錄必須是絕對路徑: %s", workDir)
		}
		parts = append(parts, FlagWorkDir, quoteWindowsArgAlways(workDir))
	}
	return strings.Join(parts, " "), nil
}

// ParseCommand 從 Run 值取出執行檔與工作目錄。沒有 --autostart 仍能解析，狀態判斷會當成參數不一致。
func ParseCommand(raw string) (Command, error) {
	args, err := splitWindowsArgs(raw)
	if err != nil {
		return Command{}, err
	}
	if len(args) == 0 {
		return Command{}, errors.New("開機項目是空的")
	}
	cmd := Command{Exe: args[0]}
	for i := 1; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == FlagAutostart:
			continue
		case arg == FlagWorkDir:
			if i+1 >= len(args) {
				return Command{}, errors.New("--workdir 缺少目錄")
			}
			i++
			cmd.WorkDir = args[i]
		case strings.HasPrefix(arg, FlagWorkDir+"="):
			cmd.WorkDir = strings.TrimPrefix(arg, FlagWorkDir+"=")
		}
	}
	if cmd.Exe == "" {
		return Command{}, errors.New("開機項目沒有執行檔路徑")
	}
	return cmd, nil
}

// ParseLaunch 解析桌面行程自己的參數（不含 argv[0]）。未知參數忽略，維持舊的「沒有命令列參數」行為。
func ParseLaunch(args []string) (Launch, error) {
	var launch Launch
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == FlagAutostart:
			launch.Autostart = true
		case arg == FlagWorkDir:
			if i+1 >= len(args) {
				return Launch{}, errors.New("--workdir 缺少目錄")
			}
			i++
			launch.WorkDir = args[i]
		case strings.HasPrefix(arg, FlagWorkDir+"="):
			launch.WorkDir = strings.TrimPrefix(arg, FlagWorkDir+"=")
		}
	}
	if launch.WorkDir != "" && !filepath.IsAbs(launch.WorkDir) {
		return Launch{}, fmt.Errorf("工作目錄必須是絕對路徑: %s", launch.WorkDir)
	}
	return launch, nil
}

// HasAutostartFlag 判斷參數裡有沒有 --autostart（第二實例的 Args 可能含或不含執行檔路徑）。
func HasAutostartFlag(args []string) bool {
	for _, arg := range args {
		if arg == FlagAutostart {
			return true
		}
	}
	return false
}

// ShouldHideWindow：開機啟動且不是設定模式時，主視窗先隱藏、只留系統匣。
func ShouldHideWindow(autostart, setupMode bool) bool {
	return autostart && !setupMode
}

// ShouldShowOnSecondInstance：第二份帶 --autostart 時不要把已在跑的視窗叫出來。
func ShouldShowOnSecondInstance(args []string) bool {
	return !HasAutostartFlag(args)
}

// IsSetupEntry 判斷伺服器是否停在首次設定（EntryURL 帶 ?setup=）。
func IsSetupEntry(entryURL string) bool {
	return strings.Contains(entryURL, "?setup=")
}

// IsEphemeralExe 判斷 go run 暫存檔：路徑在暫存資料夾或含 go-build。
func IsEphemeralExe(exe, tempDir string) bool {
	cleaned := strings.ToLower(filepath.Clean(exe))
	if strings.Contains(cleaned, "go-build") {
		return true
	}
	tempDir = strings.TrimSpace(tempDir)
	if tempDir == "" {
		return false
	}
	temp := strings.ToLower(filepath.Clean(tempDir))
	sep := string(filepath.Separator)
	return cleaned == temp || strings.HasPrefix(cleaned, temp+sep) || strings.HasPrefix(cleaned, temp+"/")
}

// PortableWorkDir 決定打開開關時要不要把目前工作目錄寫進 --workdir。
// 安裝版不需要（啟動時本來就切到固定資料目錄）；便攜版只有在工作目錄不是 exe 目錄時才寫。
func PortableWorkDir(installed bool, exeDir, cwd string) string {
	if installed {
		return ""
	}
	if samePath(exeDir, cwd) {
		return ""
	}
	return cwd
}

func quoteWindowsArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") && !needsQuote(s) {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			backslashes++
		case '"':
			for j := 0; j < 2*backslashes; j++ {
				b.WriteByte('\\')
			}
			b.WriteByte('\\')
			b.WriteByte('"')
			backslashes = 0
		default:
			for j := 0; j < backslashes; j++ {
				b.WriteByte('\\')
			}
			backslashes = 0
			b.WriteByte(c)
		}
	}
	for j := 0; j < backslashes; j++ {
		b.WriteByte('\\')
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}

func needsQuote(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return true
		}
	}
	return false
}

func splitWindowsArgs(raw string) ([]string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	var args []string
	var b strings.Builder
	inQuotes := false
	backslashes := 0
	flush := func() {
		args = append(args, b.String())
		b.Reset()
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			backslashes++
		case '"':
			for j := 0; j < backslashes/2; j++ {
				b.WriteByte('\\')
			}
			if backslashes%2 == 1 {
				b.WriteByte('"')
			} else {
				inQuotes = !inQuotes
			}
			backslashes = 0
		case ' ', '\t':
			for j := 0; j < backslashes; j++ {
				b.WriteByte('\\')
			}
			backslashes = 0
			if inQuotes {
				b.WriteByte(c)
			} else if b.Len() > 0 {
				flush()
			}
		default:
			for j := 0; j < backslashes; j++ {
				b.WriteByte('\\')
			}
			backslashes = 0
			b.WriteByte(c)
		}
	}
	for j := 0; j < backslashes; j++ {
		b.WriteByte('\\')
	}
	if inQuotes {
		return nil, errors.New("開機項目的引號沒有結束")
	}
	if b.Len() > 0 {
		flush()
	}
	return args, nil
}

func quoteWindowsArgAlways(s string) string {
	quoted := quoteWindowsArg(s)
	if len(quoted) >= 2 && quoted[0] == '"' {
		return quoted
	}
	return `"` + quoted + `"`
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
