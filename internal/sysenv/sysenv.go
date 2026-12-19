// Package sysenv 從作業系統重新讀取使用者與系統的環境變數，套用到目前的程序。
// miniapp 啟動 agent 子程序時都繼承自己的環境（os.Environ()）；Windows 上之後才加的環境變數或 PATH
// 不會出現在已經在跑的程序裡，所以 MCP server 需要的 API key 或新裝的 npx、uvx 會找不到。
// Reload 讓這些改動不必重開 miniapp 就生效。
package sysenv

import (
	"errors"
	"os"
	"sort"
	"strings"
)

// ErrUnsupported 表示這個平台沒有可以重讀的系統來源（macOS、Linux 要重開 miniapp）。
var ErrUnsupported = errors.New("這個平台不支援重新載入環境變數")

// Supported 回報目前平台能不能重新載入。
func Supported() bool { return supported }

// Reload 重讀系統與使用者環境變數並套用到目前程序，回傳有變動的變數名稱（不含值，值可能是密鑰）。
// 只新增或更新，不刪除：程序自己設的變數（例如由啟動器帶入的）保持原樣。
func Reload() ([]string, error) {
	if !supported {
		return nil, ErrUnsupported
	}
	next, err := readSystem()
	if err != nil {
		return nil, err
	}
	return apply(next, os.LookupEnv, os.Setenv)
}

// apply 把 next 寫進環境，回傳有變動的名稱（排序過）。抽出來方便測試。
func apply(next map[string]string, lookup func(string) (string, bool), set func(string, string) error) ([]string, error) {
	var changed []string
	for name, value := range next {
		if name == "" || strings.ContainsAny(name, "=\x00") {
			continue
		}
		if cur, ok := lookup(name); ok && cur == value {
			continue
		}
		if err := set(name, value); err != nil {
			return changed, err
		}
		changed = append(changed, name)
	}
	sort.Strings(changed)
	return changed, nil
}

// mergePath 依 Windows 的規則把系統 PATH 接在使用者 PATH 前面，去掉空段。
func mergePath(system, user string) string {
	var parts []string
	for _, p := range append(strings.Split(system, ";"), strings.Split(user, ";")...) {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ";")
}
