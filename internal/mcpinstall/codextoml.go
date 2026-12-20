package mcpinstall

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Codex 的 config.toml 用文字方式改：拿掉舊的 [mcp_servers.miniapp]（含子表），把新的一段接在檔尾。
// 不整檔重新序列化，使用者的註解與排版才留得住。改完再解析一次確認結果正確。

var tomlHeaderRe = regexp.MustCompile(`^\s*\[\[?\s*([^\]]+?)\s*\]\]?\s*(#.*)?$`)

// codexTablePath 把表頭的 key 拆成段，去掉引號與空白。只處理單純的寫法，複雜的交給最後的驗證。
func codexTablePath(header string) []string {
	parts := strings.Split(header, ".")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && (p[0] == '"' && p[len(p)-1] == '"' || p[0] == '\'' && p[len(p)-1] == '\'') {
			p = p[1 : len(p)-1]
		}
		parts[i] = p
	}
	return parts
}

func isServerTable(path []string, name string) bool {
	return len(path) >= 2 && path[0] == "mcp_servers" && path[1] == name
}

func tomlString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

func codexUpsert(orig []byte, name, url, token string) ([]byte, bool, error) {
	var before map[string]any
	if err := toml.Unmarshal(orig, &before); err != nil {
		return nil, false, fmt.Errorf("原設定檔不是有效的 TOML，沒有修改：%w", err)
	}
	replaced := codexMapHas(before, name)

	nl := "\n"
	if bytes.Contains(orig, []byte("\r\n")) {
		nl = "\r\n"
	}
	lines := strings.SplitAfter(string(orig), "\n")
	var kept []string
	skipping := false
	for _, line := range lines {
		if m := tomlHeaderRe.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil {
			skipping = isServerTable(codexTablePath(m[1]), name)
		}
		if !skipping {
			kept = append(kept, line)
		}
	}
	body := strings.Join(kept, "")
	body = strings.TrimRight(body, " \t\r\n")
	if body != "" {
		body += nl + nl
	}
	block := []string{
		"[mcp_servers." + name + "]",
		"url = " + tomlString(url),
		"http_headers = { Authorization = " + tomlString("Bearer "+token) + " }",
	}
	body += strings.Join(block, nl) + nl

	var after map[string]any
	if err := toml.Unmarshal([]byte(body), &after); err != nil {
		return nil, false, fmt.Errorf("原設定檔的 mcp_servers.%s 寫法無法自動取代，沒有修改：%w", name, err)
	}
	servers, _ := after["mcp_servers"].(map[string]any)
	entry, _ := servers[name].(map[string]any)
	if entry == nil || entry["url"] != url {
		return nil, false, fmt.Errorf("原設定檔的 mcp_servers.%s 寫法無法自動取代，沒有修改", name)
	}
	return []byte(body), replaced, nil
}

func codexMapHas(m map[string]any, name string) bool {
	servers, _ := m["mcp_servers"].(map[string]any)
	_, ok := servers[name]
	return ok
}

func codexHasServer(data []byte, name string) (bool, error) {
	var m map[string]any
	if err := toml.Unmarshal(data, &m); err != nil {
		return false, err
	}
	return codexMapHas(m, name), nil
}
