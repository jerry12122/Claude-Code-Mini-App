package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
)

// reviewModel 用最便宜的一級：審查每次只看一小段文字，要的是快。
const reviewModel = "haiku"

// Review 實作 agent.Reviewer：不給工具、不讀任何設定與 CLAUDE.md、不留會話，資料走 stdin。
func (r *Runner) Review(ctx context.Context, account *agent.Account, system, data string) (string, error) {
	cmd := exec.CommandContext(ctx, "claude", "-p", "--model", reviewModel, "--tools", "", "--setting-sources", "",
		"--strict-mcp-config", "--no-session-persistence", "--system-prompt", system, "--output-format", "json")
	cmd.Dir = os.TempDir()
	cmd.Env = account.Env(os.Environ())
	cmd.SysProcAttr = proc.SysProcAttr()
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error { return proc.KillTree(cmd.Process.Pid) }
	cmd.Stdin = strings.NewReader(data)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("claude 審查失敗: %w %s", err, truncate(stderr.String()+stdout.String(), 300))
	}
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return "", err
	}
	if res.IsError {
		return "", errors.New("claude 審查失敗: " + truncate(res.Result, 300))
	}
	return res.Result, nil
}
