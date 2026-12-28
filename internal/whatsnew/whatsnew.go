// Package whatsnew 是更新後彈窗要顯示的版本重點。notes.json 為手寫內容，新版在前。
package whatsnew

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

//go:embed notes.json
var raw []byte

// Note 是一個版本的重點；沒有重點的版本不寫。
type Note struct {
	Version  string   `json:"version,omitempty"`
	Action   []string `json:"action"`
	Features []string `json:"features"`
	Security []string `json:"security"`
}

// Since 合併 seen 之後、running 以內所有版本的重點；seen 為空代表全部。
func Since(seen, running string) Note {
	var notes []Note
	// 內容隨程式打包，格式錯誤由測試擋下。
	_ = json.Unmarshal(raw, &notes)
	return collect(notes, seen, running)
}

func collect(notes []Note, seen, running string) Note {
	out := Note{Action: []string{}, Features: []string{}, Security: []string{}}
	for _, n := range notes {
		v := parse(n.Version)
		if slices.Compare(v, parse(running)) > 0 || (seen != "" && slices.Compare(v, parse(seen)) <= 0) {
			continue
		}
		out.Action = append(out.Action, n.Action...)
		out.Features = append(out.Features, n.Features...)
		out.Security = append(out.Security, n.Security...)
	}
	return out
}

func parse(version string) []int {
	var parts []int
	for _, p := range strings.Split(version, ".") {
		n, _ := strconv.Atoi(p)
		parts = append(parts, n)
	}
	return parts
}
