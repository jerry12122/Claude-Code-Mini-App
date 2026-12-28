package codex

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// sideDisabledFeatures 是側問要關掉的工具類功能。唯讀 sandbox 只管檔案，這些工具有的在 sandbox 之外執行。
var sideDisabledFeatures = []string{
	"shell_tool", "unified_exec", "apps", "plugins", "multi_agent",
	"image_generation", "computer_use", "browser_use", "in_app_browser",
}

// openSideThread 從原執行緒分叉一份只在記憶體的執行緒：不寫 rollout、唯讀、關掉工具。
func openSideThread(ctx context.Context, client *appServerClient, opts agent.RunOptions) (threadID, model, effort string, err error) {
	if opts.SessionID == "" {
		return "", "", "", errors.New("codex: 側問需要既有的執行緒")
	}
	// 讀不到設定就不知道有哪些 MCP 要關，不能放行。
	var cfg configReadResult
	if err := client.call(ctx, appServerMethodConfigRead, configReadParams{CWD: opts.WorkDir, ExcludeOrigins: true}, &cfg); err != nil {
		return "", "", "", fmt.Errorf("codex: 讀不到設定，無法確認工具已關閉: %w", err)
	}
	if model = optionExtraArg(opts.ExtraArgs, agent.ArgModel); model == "" {
		model = strings.TrimSpace(cfg.Config.Model)
	}
	if effort = optionExtraArg(opts.ExtraArgs, agent.ArgEffort); effort == "" {
		effort = strings.TrimSpace(cfg.Config.ModelReasoningEffort)
	}
	servers := make(map[string]any, len(cfg.Config.MCPServers))
	for name := range cfg.Config.MCPServers {
		servers[name] = map[string]any{"enabled": false}
	}
	config := map[string]any{"web_search": "disabled", "mcp_servers": servers}
	for _, f := range sideDisabledFeatures {
		config["features."+f] = false
	}

	var res threadSessionResult
	if err := client.call(ctx, appServerMethodThreadFork, threadForkParams{
		ThreadID:              opts.SessionID,
		Model:                 model,
		CWD:                   opts.WorkDir,
		Ephemeral:             true,
		ApprovalPolicy:        "never",
		Sandbox:               "read-only",
		DeveloperInstructions: opts.SystemInstruction,
		ExcludeTurns:          true,
		Config:                config,
	}, &res); err != nil {
		return "", "", "", err
	}
	if res.Thread.ID == opts.SessionID {
		return "", "", "", errors.New("codex: 側問沒有分叉出新的執行緒")
	}
	if err := validateChatThreadSessionResult(res, "", opts.WorkDir, model, false); err != nil {
		return "", "", "", err
	}
	if err := validateSandboxReadOnly(res.Sandbox); err != nil {
		return "", "", "", err
	}
	if model == "" {
		model = strings.TrimSpace(res.Model)
	}
	return res.Thread.ID, model, effort, nil
}
