// Package plugins 讀取與執行 Claude Code 格式的外掛，只支援 UserPromptSubmit 的 command hook，另外可以帶介面主題（theme.go）。
// 格式與差異見 docs/spec/plugins.md。
package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

const (
	hookEvent      = "UserPromptSubmit"
	defaultTimeout = 30
	maxTimeout     = 120
)

var (
	namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	placeholder = regexp.MustCompile(`\$\{(?:CLAUDE_|user_config\.)[^}]*\}`)
)

// Hook 是一個可以執行的 command hook；Command 與 Args 裡的佔位符還沒替換。
type Hook struct {
	Command string
	Args    []string
	Timeout time.Duration
}

// Plugin 是 plugins/ 底下的一個資料夾。Hooks 為空＝不可執行，原因在 Unsupported。
type Plugin struct {
	Name, Description, Root string
	Hooks                   []Hook
	Themes                  []Theme
	Unsupported             []string
}

// Dir 是外掛資料夾的絕對路徑，與 config.yaml 一樣放在伺服器工作目錄。
func Dir() (string, error) { return filepath.Abs("plugins") }

// List 每次都重新讀檔，改外掛不必重啟。單一外掛有問題只反映在它自己的 Unsupported。
func List(dir string) ([]Plugin, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Plugin
	for _, e := range entries {
		root := filepath.Join(dir, e.Name())
		// 用 Stat 而不是 e.IsDir，開發外掛時可以用連結指向別處的資料夾。
		if st, err := os.Stat(root); !namePattern.MatchString(e.Name()) || err != nil || !st.IsDir() {
			continue
		}
		p := Plugin{Name: e.Name(), Root: root}
		p.readManifest()
		p.readThemes()
		p.readHooks()
		slices.Sort(p.Unsupported)
		p.Unsupported = slices.Compact(p.Unsupported)
		out = append(out, p)
	}
	return out, nil
}

func (p *Plugin) unsupported(format string, args ...any) {
	p.Unsupported = append(p.Unsupported, fmt.Sprintf(format, args...))
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Windows 記事本存檔可能帶 BOM，encoding/json 不接受。
	return json.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), v)
}

func (p *Plugin) readManifest() {
	var m struct {
		Description string          `json:"description"`
		Hooks       json.RawMessage `json:"hooks"`
	}
	err := readJSON(filepath.Join(p.Root, ".claude-plugin", "plugin.json"), &m)
	if errors.Is(err, fs.ErrNotExist) {
		return // plugin.json 是選填
	}
	if err != nil {
		p.unsupported("plugin.json 格式錯誤")
		return
	}
	p.Description = m.Description
	if len(m.Hooks) > 0 {
		p.unsupported("plugin.json 的 hooks 欄位（請改放 hooks/hooks.json）")
	}
}

func (p *Plugin) readHooks() {
	var file struct {
		Hooks   map[string]json.RawMessage `json:"hooks"`
		Modules []json.RawMessage          `json:"modules"`
	}
	err := readJSON(filepath.Join(p.Root, "hooks", "hooks.json"), &file)
	switch {
	case errors.Is(err, fs.ErrNotExist) && len(p.Themes) > 0:
		return // 只有主題的外掛不需要 hook
	case errors.Is(err, fs.ErrNotExist):
		p.unsupported("缺少 hooks/hooks.json")
		return
	case err != nil:
		p.unsupported("hooks/hooks.json 格式錯誤")
		return
	case file.Hooks == nil && file.Modules == nil:
		p.unsupported("hooks/hooks.json 最外層缺少 hooks")
		return
	}
	if len(file.Modules) > 0 {
		p.unsupported("Claude Code mod（modules）")
	}
	for event := range file.Hooks {
		if event != hookEvent {
			p.unsupported("事件 %s", event)
		}
	}
	raw, ok := file.Hooks[hookEvent]
	if !ok {
		return
	}
	var groups []struct {
		Hooks []struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Timeout float64  `json:"timeout"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &groups); err != nil {
		p.unsupported("hooks/hooks.json 的 %s 格式錯誤", hookEvent)
		return
	}
	for _, g := range groups {
		for _, h := range g.Hooks {
			if h.Type != "command" {
				p.unsupported("hook 類型 %s", h.Type)
				continue
			}
			if h.Command == "" || h.Args == nil {
				p.unsupported("沒有 args 的 hook（shell 寫法）")
				continue
			}
			if bad := unknownPlaceholders(append([]string{h.Command}, h.Args...)); len(bad) > 0 {
				for _, name := range bad {
					p.unsupported("佔位符 %s", name)
				}
				continue
			}
			if h.Timeout <= 0 {
				h.Timeout = defaultTimeout
			}
			timeout := time.Duration(min(h.Timeout, maxTimeout) * float64(time.Second))
			p.Hooks = append(p.Hooks, Hook{Command: h.Command, Args: h.Args, Timeout: timeout})
		}
	}
}

func unknownPlaceholders(values []string) (out []string) {
	for _, v := range values {
		for _, name := range placeholder.FindAllString(v, -1) {
			if name != "${CLAUDE_PLUGIN_ROOT}" && name != "${CLAUDE_PROJECT_DIR}" {
				out = append(out, name)
			}
		}
	}
	return out
}
