package cmdguard

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Ledger 記住一個會話建立過哪些位置，之後刪自己做的東西就不必問。
// 只記「宣告要建立」；真的刪除時還會核對檔案的建立時間，所以對既有資料夾下 mkdir -p 騙不過去。
// ponytail: 只在記憶體，伺服器重啟後改由審查判斷。
type Ledger struct {
	mu    sync.Mutex
	made  map[string]time.Time
	moved bool // 這一輪的指令可能換過工作資料夾
}

// 會讓下一道指令換位置，或換到哪裡看不出來的寫法。多認只是改走審查。
var moves = regexp.MustCompile(`(?i)(^|[^\w-])(cd|chdir|pushd|popd|source|eval|sl|(set|push|pop)-location)([^\w-]|$)|(^|[;&|({\n])\s*\.\s`)

// StartTurn 在每次啟動 Claude 時呼叫：新的程序從專案資料夾開始。
func (l *Ledger) StartTurn() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.moved = false
}

// AtHome：這一輪到目前為止都還在專案資料夾，相對路徑可以照專案資料夾解讀。
func (l *Ledger) AtHome() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.moved
}

const maxLedger = 2000

// Note 從一次工具呼叫記下它要建立的檔案或資料夾。
func (l *Ledger) Note(workDir, tool string, input json.RawMessage) {
	var in struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(input, &in) != nil {
		return
	}
	var paths []string
	moved := false
	switch tool {
	case "Agent", "Task", "EnterWorktree", "ExitWorktree":
		moved = true // 子代理或 worktree 可能在別的資料夾
	case "PowerShell":
		moved = moves.MatchString(in.Command)
	case "Write":
		paths = []string{resolvePath(workDir, in.FilePath)}
	case "Bash":
		paths, moved = created(in.Command, workDir), moves.MatchString(in.Command)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.moved = l.moved || moved
	if l.made == nil {
		l.made = map[string]time.Time{}
	}
	for _, p := range paths {
		if _, old := l.made[fold(p)]; p != "" && !old && len(l.made) < maxLedger {
			l.made[fold(p)] = time.Now()
		}
	}
}

// At 回傳 path 或包住它的資料夾是什麼時候由這個會話建立的。
func (l *Ledger) At(path string) (time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for p := fold(path); ; p = filepath.Dir(p) {
		if at, ok := l.made[p]; ok {
			return at, true
		}
		if filepath.Dir(p) == p {
			return time.Time{}, false
		}
	}
}

func created(cmd, workDir string) (out []string) {
	for _, c := range parseShell(cmd, workDir, false, shellVars(), resolvePath, isDir).commands {
		add := func(w word) {
			if w.static && !w.glob {
				out = append(out, resolvePath(c.dir, w.text))
			}
		}
		for _, w := range c.writes {
			add(w)
		}
		args := c.args()
		if len(args) < 2 {
			continue
		}
		var rest []word // 去掉旗標後的參數
		for _, a := range args[1:] {
			if len(a.text) > 0 && a.text[0] != '-' {
				rest = append(rest, a)
			}
		}
		switch program(args[0].text) {
		case "mkdir":
			for _, w := range rest {
				add(w)
			}
		case "git":
			// git clone <網址> <資料夾>、git worktree add [-b 分支] <資料夾> [起點]：每個參數都記，多記的在刪除時對不上建立時間。
			if len(rest) > 2 && (rest[0].text == "clone" || rest[0].text == "worktree" && rest[1].text == "add") {
				for _, w := range rest[1:] {
					add(w)
				}
			}
		}
	}
	return out
}
