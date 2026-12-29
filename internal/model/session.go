package model

import (
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// DefaultLabel 是沒有指定 model、也無從得知 CLI 會用哪一個時的顯示文字。不猜名稱：猜錯比不寫更誤導。
const DefaultLabel = "預設模型"

func unknownDefault(provider string) Info {
	return Info{Provider: provider, DisplayText: DefaultLabel, Source: SourceUnknown}
}

// ResolveForSession 在 CLI 還沒回報之前，依旗標與 acct 帳號的設定檔推論 session model。
func ResolveForSession(provider string, cliArgs []string, acct *agent.Account) Info {
	flag := ParseModelFromCliArgs(cliArgs)
	switch provider {
	case agent.TypeClaude:
		return resolveClaudeOffline(flag, acct)
	case agent.TypeCursor:
		return resolveCursorOffline(flag)
	case agent.TypeCodex:
		return ExtractFromCodexLines(nil, flag, acct)
	case agent.TypeKiro, agent.TypeKiroACP:
		return ResolveKiro(flag)
	case agent.TypeAntigravity, agent.TypeGemini:
		return ExtractFromAntigravityLines(nil, flag)
	default:
		return Info{Provider: provider, DisplayText: "—", Source: SourceUnknown}
	}
}

func resolveClaudeOffline(cliFlag string, acct *agent.Account) Info {
	if m := strings.TrimSpace(cliFlag); m != "" {
		return Info{
			Provider:    agent.TypeClaude,
			Model:       m,
			DisplayText: FormatDisplay(m),
			Source:      SourceCliFlag,
			RawDetail:   "--model flag",
			Ok:          true,
		}
	}
	if m := readClaudeSettingsModel(acct); m != "" {
		return Info{
			Provider:    agent.TypeClaude,
			Model:       m,
			DisplayText: FormatDisplay(m),
			Source:      SourceGlobalConfig,
			RawDetail:   "~/.claude/settings.json model",
			Ok:          true,
		}
	}
	return unknownDefault(agent.TypeClaude)
}

func resolveCursorOffline(cliFlag string) Info {
	if m := strings.TrimSpace(cliFlag); m != "" {
		return Info{
			Provider:    agent.TypeCursor,
			Model:       m,
			DisplayText: FormatDisplay(m),
			Source:      SourceCliFlag,
			Ok:          true,
		}
	}
	return unknownDefault(agent.TypeCursor)
}

// ResolveKiro：--model → settings.defaultModel → list-models default。
func ResolveKiro(cliFlag string) Info {
	if m := strings.TrimSpace(cliFlag); m != "" {
		return Info{
			Provider:    agent.TypeKiro,
			Model:       m,
			DisplayText: FormatDisplay(m),
			Source:      SourceCliFlag,
			RawDetail:   "--model flag",
			Ok:          true,
		}
	}
	if m := readKiroSettingsModel(); m != "" {
		return Info{
			Provider:    agent.TypeKiro,
			Model:       m,
			DisplayText: FormatDisplay(m),
			Source:      SourceGlobalConfig,
			RawDetail:   "~/.kiro/settings/cli.json chat.defaultModel",
			Ok:          true,
		}
	}
	if m := readKiroListModelsDefault(); m != "" {
		return Info{
			Provider:    agent.TypeKiro,
			Model:       m,
			DisplayText: FormatDisplay(m),
			Source:      SourceListModels,
			RawDetail:   "kiro-cli --list-models default_model",
			Ok:          true,
		}
	}
	return unknownDefault(agent.TypeKiro)
}

// AgentSnapshot 將 Info 轉為 agent.Event 用的 ModelSnapshot。
func AgentSnapshot(i Info) *agent.ModelSnapshot {
	if !i.Ok || strings.TrimSpace(i.Model) == "" {
		if strings.TrimSpace(i.DisplayText) == "" || i.DisplayText == "—" {
			return nil
		}
	}
	return &agent.ModelSnapshot{
		Model:       i.Model,
		DisplayText: i.DisplayText,
		Source:      string(i.Source),
	}
}

// InfoFromStream 由 stream init 建立 Info。
func InfoFromStream(provider, modelName string) Info {
	m := strings.TrimSpace(modelName)
	if m == "" {
		return Info{Provider: provider, DisplayText: "—", Source: SourceUnknown}
	}
	return Info{
		Provider:    provider,
		Model:       m,
		DisplayText: FormatDisplay(m),
		Source:      SourceInitEvent,
		RawDetail:   "stream init.model",
		Ok:          true,
	}
}
