package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/shell"
)

const (
	maxOutputBytes  = 64 << 10
	maxMessageRunes = 10000
	blockedNotice   = "外掛要求擋下這則訊息，但訊息已經送出"
)

// Input 是交給 hook 的訊息資料。
type Input struct{ SessionID, Cwd, PermissionMode, Prompt string }

// Run 執行一個 hook，回傳要顯示給使用者的文字；空字串＝沒有要顯示的內容。
// 錯誤會寫進日誌，所以不含 prompt 與 hook 的輸出（輸出裡可能有 prompt）。
func Run(ctx context.Context, p Plugin, h Hook, in Input) (string, error) {
	stdin, err := json.Marshal(map[string]string{
		"session_id": in.SessionID, "transcript_path": "", "cwd": in.Cwd, "permission_mode": in.PermissionMode,
		"hook_event_name": hookEvent, "prompt": in.Prompt,
	})
	if err != nil {
		return "", err
	}
	expand := strings.NewReplacer("${CLAUDE_PLUGIN_ROOT}", p.Root, "${CLAUDE_PROJECT_DIR}", in.Cwd)
	args := make([]string, len(h.Args))
	for i, a := range h.Args {
		args[i] = expand.Replace(a)
	}
	res, err := shell.RunDirect(ctx, shell.DirectOptions{
		Executable: expand.Replace(h.Command), Args: args, Dir: in.Cwd, Stdin: stdin, Timeout: h.Timeout, MaxOutput: maxOutputBytes,
		Env: []string{"CLAUDE_PLUGIN_ROOT=" + p.Root, "CLAUDE_PROJECT_DIR=" + in.Cwd},
	})
	if err != nil {
		return "", err
	}
	if res.TimedOut {
		return "", errors.New("逾時或已取消")
	}
	return interpret(res)
}

func interpret(res *shell.DirectResult) (string, error) {
	if res.ExitCode == 2 {
		// python 找不到腳本也是結束碼 2。Claude Code 同樣把這種情況當成執行失敗，不是要擋訊息。
		if strings.TrimSpace(res.Stdout) == "" && (strings.Contains(res.Stderr, "No such file") || strings.Contains(res.Stderr, "can't open")) {
			return "", errors.New("找不到外掛的程式檔")
		}
		return blocked(res.Stderr), nil
	}
	if res.ExitCode != 0 {
		return "", fmt.Errorf("結束碼 %d", res.ExitCode)
	}
	out := strings.TrimSpace(res.Stdout)
	if !strings.HasPrefix(out, "{") {
		return "", nil // 純文字在 Claude Code 是給模型的脈絡，這裡不支援
	}
	var reply struct {
		SystemMessage string `json:"systemMessage"`
		Decision      string `json:"decision"`
		Reason        string `json:"reason"`
	}
	if json.Unmarshal([]byte(out), &reply) != nil {
		return "", errors.New("輸出不是有效的 JSON")
	}
	if reply.Decision == "block" {
		return blocked(reply.Reason), nil
	}
	return limit(reply.SystemMessage), nil
}

func blocked(reason string) string {
	if reason = strings.TrimSpace(reason); reason == "" {
		return blockedNotice
	}
	return limit(blockedNotice + "：" + reason)
}

func limit(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxMessageRunes {
		return string(r[:maxMessageRunes])
	}
	return s
}
