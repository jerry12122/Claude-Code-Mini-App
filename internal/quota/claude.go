package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/usage"
)

type ClaudeFetcher struct{}

func (f *ClaudeFetcher) Provider() string { return agent.TypeClaude }

func (f *ClaudeFetcher) Fetch(ctx context.Context, account *agent.Account) (Snapshot, error) {
	text, _ := runClaudeUsageText(ctx, account)
	info := usage.FromClaudeUsageText(text)
	if len(info.Windows) == 0 {
		if oauthInfo, err := fetchClaudeOAuth(ctx, account); err == nil && oauthInfo != nil {
			info = oauthInfo
		}
	}
	snap := snapshotFromInfo(agent.TypeClaude, info)
	if snap.DisplayText == "—" {
		return snap, fmt.Errorf("claude quota: no session/week data")
	}
	return snap, nil
}

func runClaudeUsageText(ctx context.Context, account *agent.Account) (string, error) {
	cmd := exec.CommandContext(ctx, "claude", "-p", "/usage")
	if account != nil {
		cmd.Env = account.Env(os.Environ())
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr = proc.SysProcAttr()
	_ = cmd.Run()
	text := stdout.String()
	if strings.TrimSpace(text) == "" {
		text = stderr.String()
	}
	return text, nil
}

var (
	claudeUA     string
	claudeUAOnce sync.Once
)

func claudeUserAgent() string {
	claudeUAOnce.Do(func() {
		cmd := exec.Command("claude", "--version")
		cmd.SysProcAttr = proc.SysProcAttr()
		out, err := cmd.CombinedOutput()
		ver := strings.TrimSpace(string(out))
		ver = strings.TrimSuffix(ver, "(Claude Code)")
		ver = strings.TrimSpace(ver)
		if err != nil || ver == "" {
			ver = "2.1.0"
		}
		claudeUA = "claude-code/" + ver
	})
	return claudeUA
}

// claudeConfigDir 回傳帳號實際用的 Claude 設定目錄；沒設 CLAUDE_CONFIG_DIR 時是 ~/.claude。
func claudeConfigDir(account *agent.Account) (string, error) {
	if dir := strings.TrimSpace(account.Lookup("CLAUDE_CONFIG_DIR", nil)); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude"), nil
}

func fetchClaudeOAuth(ctx context.Context, account *agent.Account) (*usage.QuotaInfo, error) {
	dir, err := claudeConfigDir(account)
	if err != nil {
		return nil, err
	}
	credPath := filepath.Join(dir, ".credentials.json")
	raw, err := os.ReadFile(credPath)
	if err != nil {
		return nil, err
	}
	var cred struct {
		ClaudeAiOauth *struct {
			AccessToken string `json:"accessToken"`
		} `json:"claudeAiOauth"`
	}
	if err := json.Unmarshal(raw, &cred); err != nil {
		return nil, err
	}
	if cred.ClaudeAiOauth == nil || cred.ClaudeAiOauth.AccessToken == "" {
		return nil, fmt.Errorf("no oauth access token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.anthropic.com/api/oauth/usage", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cred.ClaudeAiOauth.AccessToken)
	req.Header.Set("anthropic-beta", "oauth-2-0-2025-04-20")
	req.Header.Set("User-Agent", claudeUserAgent())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oauth usage http %d", resp.StatusCode)
	}
	return usage.FromClaudeOAuthUsageJSON(body)
}
