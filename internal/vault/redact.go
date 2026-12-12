package vault

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"
)

const redacted = "[REDACTED]"

// minEncodedLen：編碼形式短於這個長度就不展開，避免把一般文字誤遮。
const minEncodedLen = 8

// variants 回傳 secret 的字面值與常見編碼形式（Base64 三種位元組對齊、URL-safe Base64、hex、百分比編碼）。
// 密文被 agent 要求編碼後印出時，字面比對會漏掉；這裡把會在輸出裡出現的形式一併列入。
func variants(secret []byte) []string {
	out := []string{string(secret)}
	if len(secret) == 0 {
		return out
	}
	add := func(s string) {
		if len(s) >= minEncodedLen {
			out = append(out, s)
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
		add(enc.EncodeToString(secret)) // 對齊 0 且含 padding：獨立出現時整段取代
		raw := enc.WithPadding(base64.NoPadding)
		// k 個前置位元組讓編碼從不同的位元組位置開始；去掉受前置位元組影響的開頭字元，
		// 與受後續位元組影響的結尾字元，剩下的就是密文在任何對齊下都固定出現的片段。
		for k, skip := range []int{0, 2, 3} {
			e := raw.EncodeToString(append(make([]byte, k), secret...))
			if end := 8 * (k + len(secret)) / 6; end > skip {
				add(e[skip:end])
			}
		}
	}
	add(hex.EncodeToString(secret))
	add(strings.ToUpper(hex.EncodeToString(secret)))
	add(url.QueryEscape(string(secret)))
	add(strings.ReplaceAll(url.QueryEscape(string(secret)), "+", "%20"))
	return out
}

// Redact 把 text 中每個 secrets（含其常見編碼形式）的出現處換成 [REDACTED]；
// 長的先換，避免短密文是長密文子字串時殘留片段。
func Redact(text string, secrets ...[]byte) string {
	var strs []string
	for _, s := range secrets {
		if len(s) > 0 {
			strs = append(strs, variants(s)...)
		}
	}
	sort.Slice(strs, func(i, j int) bool { return len(strs[i]) > len(strs[j]) })
	for _, s := range strs {
		text = strings.ReplaceAll(text, s, redacted)
	}
	return text
}

// RedactCut 先遮罩再截斷到 max 位元組（退到字元邊界）。alreadyCut 表示擷取端已經截過。
// 只要輸出被截過，結尾若是任何密文的前綴就連同捨棄，避免洩出部分密文。
// 回傳的 bool 是「輸出是否被截斷」。
func RedactCut(text string, max int, alreadyCut bool, secrets ...[]byte) (string, bool) {
	text = Redact(text, secrets...)
	cut := alreadyCut
	if len(text) > max {
		i := max
		for i > 0 && !utf8.RuneStart(text[i]) {
			i--
		}
		text, cut = text[:i], true
	}
	if !cut {
		return text, false
	}
	for trimmed := true; trimmed; {
		trimmed = false
		for _, s := range secrets {
			for k := min(len(s)-1, len(text)); k > 0; k-- {
				if strings.HasSuffix(text, string(s[:k])) {
					text, trimmed = text[:len(text)-k], true
					break
				}
			}
		}
	}
	return text, true
}
