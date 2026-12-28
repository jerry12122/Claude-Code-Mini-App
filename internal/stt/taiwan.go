package stt

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// 字典來源與授權見 opencc/README.md。
var (
	//go:embed opencc/STCharacters.txt
	stCharacters string
	//go:embed opencc/STPhrases.txt
	stPhrases string
	//go:embed opencc/TWVariants.txt
	twVariants string
)

type converter struct {
	words      map[string]string // 簡體字與詞 → 正體
	longest    int               // 最長詞的字數
	simplified map[rune]bool     // 只在簡體出現的字
	variants   *strings.Replacer
}

var loadConverter = sync.OnceValue(func() *converter {
	c := &converter{words: map[string]string{}, simplified: map[rune]bool{}}
	var variants []string
	for from, to := range entries(twVariants) {
		if from != to[0] {
			variants = append(variants, from, to[0])
		}
	}
	// OpenCC 用「臺」，台灣日常寫「台」。
	c.variants = strings.NewReplacer(append(variants, "臺", "台")...)
	for from, to := range entries(stPhrases) {
		c.words[from] = to[0]
		c.longest = max(c.longest, utf8.RuneCountInString(from))
	}
	for from, to := range entries(stCharacters) {
		c.words[from] = to[0]
		if r, _ := utf8.DecodeRuneInString(from); !slices.Contains(to, from) {
			c.simplified[r] = true
		}
	}
	return c
})

func entries(dict string) func(yield func(string, []string) bool) {
	return func(yield func(string, []string) bool) {
		for line := range strings.Lines(dict) {
			from, to, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if ok && !strings.HasPrefix(from, "#") && !yield(from, strings.Fields(to)) {
				return
			}
		}
	}
}

// Taiwan 把簡體或簡繁混雜的中文轉成台灣正體，只換字形、不換用詞。
// 沒有簡體字時原樣回傳：「里、后、只」這類簡繁同形的字，在正體文章裡不能動。
func Taiwan(text string) string {
	c := loadConverter()
	if !strings.ContainsFunc(text, func(r rune) bool { return c.simplified[r] }) {
		return text
	}
	runes := []rune(text)
	var out strings.Builder
	for i := 0; i < len(runes); {
		n := min(c.longest, len(runes)-i)
		for ; n > 0; n-- {
			if to, ok := c.words[string(runes[i:i+n])]; ok {
				out.WriteString(to)
				break
			}
		}
		if n == 0 {
			out.WriteRune(runes[i])
			n = 1
		}
		i += n
	}
	return c.variants.Replace(out.String())
}
