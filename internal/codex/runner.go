package codex

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func init() {
	agent.Register(agent.TypeCodex, func() agent.Runner {
		return &Runner{}
	})
}

// Runner 是 Codex 的 agent.Runner 實作。
// 一般聊天與 Plan 問答都走短命 `codex app-server`；`codex exec` 必須先關 stdin 才開回合，無法真正插話。
// 參考：docs/spec/codex-cli.md
type Runner struct{}

func (r *Runner) Name() string { return agent.TypeCodex }

// SupportsSteer 表示 Codex 可用 app-server 的 turn/steer 把訊息追加進進行中的回合。
func (r *Runner) SupportsSteer() bool { return true }

// SupportsSide 表示 Codex 可用 app-server 的 thread/fork（ephemeral）回答側問。
func (r *Runner) SupportsSide() bool { return true }

// SetDefaultCollaborationMode 透過短命 codex app-server 將既定執行緒切回 Default 模式（不啟動新回合）。
func (r *Runner) SetDefaultCollaborationMode(ctx context.Context, opts agent.RunOptions) error {
	return runSetDefaultCollaborationMode(ctx, opts)
}

func (r *Runner) Run(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) error {
	if opts.Side {
		return r.runChatAppServer(ctx, opts, cb)
	}
	switch mode := optionExtraArg(opts.ExtraArgs, agent.ArgCodexMode); mode {
	case "", "exec":
		return r.runChatAppServer(ctx, opts, cb)
	case "questions":
		return r.runQuestionsAppServer(ctx, opts, cb)
	default:
		err := fmt.Errorf("codex: unsupported codex_mode %q", mode)
		cb(agent.Event{Type: agent.EventError, Err: err})
		return err
	}
}

// codexEnv 組 codex 子程序環境：伺服器環境套上帳號，再拿掉 TERM。
func codexEnv(account *agent.Account) []string {
	base := account.Env(os.Environ())
	out := make([]string, 0, len(base))
	for _, e := range base {
		if strings.HasPrefix(e, "TERM=") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// stdinNotice：即使 stdin 已關閉，0.159.x 仍固定印在 stderr，不是錯誤內容。
const stdinNotice = "Reading additional input from stdin..."

func classifyRunnerError(stderr string, waitErr error) error {
	s := strings.TrimSpace(strings.ReplaceAll(stderr, stdinNotice, ""))
	if strings.Contains(strings.ToLower(s), "unauthorized") ||
		strings.Contains(strings.ToLower(s), "not logged in") ||
		strings.Contains(strings.ToLower(s), "authentication") {
		return fmt.Errorf("codex 認證失敗：請在本機執行 codex login，或設定 CODEX_API_KEY / CODEX_BIN。原始訊息：%s", s)
	}
	if s != "" {
		return fmt.Errorf("codex failed: %s", s)
	}
	return waitErr
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
