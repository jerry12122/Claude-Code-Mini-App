package usage

import (
	"regexp"
	"strconv"
	"strings"
)

// ansiRe 去掉終端機色彩與游標控制碼（kiro 用量文字會夾帶）。
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|\x1b[A-Za-z]`)

func parseFloat(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}
