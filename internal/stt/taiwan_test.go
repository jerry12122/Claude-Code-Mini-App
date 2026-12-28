package stt

import "testing"

func TestTaiwan(t *testing.T) {
	for in, want := range map[string]string{
		"把这个 bug 修好之后，开新分支送 PR。":   "把這個 bug 修好之後，開新分支送 PR。",
		"手机版侧栏打不开，是不是 Safari 的问题？": "手機版側欄打不開，是不是 Safari 的問題？",
		"只有三只猫，皇后在后面，头发发白":         "只有三隻貓，皇后在後面，頭髮發白",
		"幫我看一下外掛的逾時上限，台灣的裡面":       "幫我看一下外掛的逾時上限，台灣的裡面",
		// 已是正體時，簡繁同形的字不能被改掉。
		"皇后和里長在公里外乾杯，只有台北": "皇后和里長在公里外乾杯，只有台北",
		"台湾的裏面":          "台灣的裡面",
		"commit, README": "commit, README",
		"":               "",
	} {
		if got := Taiwan(in); got != want {
			t.Errorf("Taiwan(%q) = %q，應為 %q", in, got, want)
		}
	}
}
