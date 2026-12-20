package model

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// Source 表示 model 字串的取得方式。
type Source string

const (
	SourceInitEvent    Source = "init_event"
	SourceResultEvent  Source = "result_event"
	SourceCliFlag      Source = "cli_flag"
	SourceGlobalConfig Source = "global_config"
	SourceListModels   Source = "list_models"
	SourceUnknown      Source = "unknown"
)

// Info 是正規化後的 session model 資訊。
type Info struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	DisplayText string `json:"display_text"`
	Source      Source `json:"source"`
	RawDetail   string `json:"raw_detail,omitempty"`
	Ok          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
}

// FormatDisplay 組成前端 badge 顯示字串（與 quota display_text 同層級：後端組好、前端直接顯示）。
func FormatDisplay(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return "—"
	}
	return m
}

// ExtractFromAntigravityLines 從 agy/gemini stream-json 擷取 model。
// 優先序：init.model / result.model → result.stats.models key → --model flag → 預設 gemini-3.8-flash-high。
func ExtractFromAntigravityLines(lines []string, cliFlag string) Info {
	out := Info{Provider: "antigravity"}

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj struct {
			Model string `json:"model"`
			Init  *struct {
				Model string `json:"model"`
			} `json:"init"`
			Result *struct {
				Model string `json:"model"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		m := obj.Model
		if m == "" && obj.Init != nil {
			m = obj.Init.Model
		}
		if m == "" && obj.Result != nil {
			m = obj.Result.Model
		}
		if strings.TrimSpace(m) != "" {
			out.Model = strings.TrimSpace(m)
			out.Source = SourceInitEvent
			out.RawDetail = "stream model"
			out.Ok = true
			out.DisplayText = FormatDisplay(out.Model)
			return out
		}
	}

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj struct {
			Stats struct {
				Models map[string]json.RawMessage `json:"models"`
			} `json:"stats"`
		}
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		for k := range obj.Stats.Models {
			k = strings.TrimSpace(k)
			if k != "" {
				out.Model = k
				out.Source = SourceResultEvent
				out.RawDetail = "result.stats.models key"
				out.Ok = true
				out.DisplayText = FormatDisplay(out.Model)
				return out
			}
		}
	}

	if m := strings.TrimSpace(cliFlag); m != "" {
		out.Model = m
		out.Source = SourceCliFlag
		out.RawDetail = "--model flag"
		out.Ok = true
		out.DisplayText = FormatDisplay(out.Model)
		return out
	}

	out.Model = "gemini-3.8-flash-high"
	out.Source = SourceGlobalConfig
	out.RawDetail = "antigravity 預設模型"
	out.Ok = true
	out.DisplayText = FormatDisplay(out.Model)
	return out
}

// ExtractFromCodexLines 從 codex exec --json JSONL 擷取 model。
// 官方 stream 目前不含 model（openai/codex#14736）；僅能依 -m flag 或全域設定。
func ExtractFromCodexLines(lines []string, cliFlag string) Info {
	out := Info{Provider: "codex"}

	// 前向相容：若未來 thread.started 帶 model，直接採用。
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj struct {
			Type  string `json:"type"`
			Model string `json:"model"`
		}
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if obj.Type == "thread.started" && strings.TrimSpace(obj.Model) != "" {
			out.Model = strings.TrimSpace(obj.Model)
			out.Source = SourceInitEvent
			out.RawDetail = "thread.started.model"
			out.Ok = true
			out.DisplayText = FormatDisplay(out.Model)
			return out
		}
	}

	if m := strings.TrimSpace(cliFlag); m != "" {
		out.Model = m
		out.Source = SourceCliFlag
		out.RawDetail = "-m/--model flag"
		out.Ok = true
		out.DisplayText = FormatDisplay(out.Model)
		return out
	}

	if m := readCodexConfigModel(); m != "" {
		out.Model = m
		out.Source = SourceGlobalConfig
		out.RawDetail = "~/.codex/config.toml model"
		out.Ok = true
		out.DisplayText = FormatDisplay(out.Model)
		return out
	}

	out.Error = "codex JSONL 無 model 欄位；需 -m 或 config.toml fallback"
	out.Source = SourceUnknown
	out.DisplayText = "—"
	return out
}

func readKiroSettingsModel() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".kiro", "settings", "cli.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		DefaultModel string `json:"chat.defaultModel"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.DefaultModel)
}

func readKiroListModelsDefault() string {
	// 無 exec 時無法 live 查；由 ResolveKiro 走 settings 即可。
	return ""
}

func readClaudeSettingsModel() string {
	dir := agent.DefaultConfigDir(agent.TypeClaude)
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Model)
}

func readCodexConfigModel() string {
	dir := agent.DefaultConfigDir(agent.TypeCodex)
	if dir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return ""
	}
	// 簡易 TOML：model = "..." 或 model="..."
	re := regexp.MustCompile(`(?m)^\s*model\s*=\s*"(.*?)"\s*$`)
	if m := re.FindStringSubmatch(string(b)); len(m) > 1 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

var kiroDefaultRe = regexp.MustCompile(`(?m)^\*\s+(\S+)`)

// ParseModelFromCliArgs 從 cli_extra_args（或 argv 切片）取出 --model / -m 值。
func ParseModelFromCliArgs(args []string) string {
	for i, a := range args {
		a = strings.TrimSpace(a)
		if a == "--model" || a == "-m" {
			if i+1 < len(args) {
				return strings.TrimSpace(args[i+1])
			}
		}
		if strings.HasPrefix(a, "--model=") {
			return strings.TrimSpace(strings.TrimPrefix(a, "--model="))
		}
	}
	return ""
}
