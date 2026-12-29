package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const okColors = `{"background":"#04121a","surface":"#0b1f2a","text":"#e6f4f7","accent":"#ffe600"}`

func readTheme(t *testing.T, file, body string) (Plugin, Theme) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "pack", "themes", file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	p := list(t, dir)["pack"]
	if len(p.Themes) != 1 {
		t.Fatalf("themes=%+v", p.Themes)
	}
	return p, p.Themes[0]
}

// 附的範例要能直接用；CSS 只能有變數與數字，主題檔不能夾帶別的樣式。
func TestExampleThemes(t *testing.T) {
	p := list(t, filepath.Join("..", "..", "docs", "examples", "plugins"))["theme-pack"]
	if len(p.Themes) != 2 || len(p.Unsupported) != 0 {
		t.Fatalf("themes=%d unsupported=%v", len(p.Themes), p.Unsupported)
	}
	safe := regexp.MustCompile(`^(html\[data-pack\](\[data-theme="(dark|light)"\])? \{( --[a-z0-9-]+: [0-9. px]+;)+ \}\n)+$`)
	for _, th := range p.Themes {
		if th.Error != "" || len(th.Modes) != 2 || !safe.MatchString(th.CSS) {
			t.Errorf("%s error=%q modes=%v css=%s", th.ID, th.Error, th.Modes, th.CSS)
		}
	}
}

func TestThemeValidation(t *testing.T) {
	with := func(old, new string) string { return `{"dark":` + strings.Replace(okColors, old, new, 1) + `}` }
	for _, tc := range []struct{ name, file, body, want string }{
		{"最少欄位", "a.json", `{"dark":` + okColors + `}`, ""},
		{"記事本 BOM", "a.json", "\ufeff" + `{"name":"甲","light":{"background":"#ffffff","surface":"#ffffff","text":"#000000","accent":"#ffffff"}}`, ""},
		{"檔名", "A b.json", `{}`, "檔名"},
		{"壞 JSON", "a.json", `{`, "JSON"},
		{"打錯欄位", "a.json", `{"drak":{}}`, "drak"},
		{"沒有顏色", "a.json", `{"name":"x"}`, "至少要有一個"},
		{"型別", "a.json", `{"radius":"6"}`, "型別"},
		{"base", "a.json", `{"base":"x","dark":` + okColors + `}`, "base"},
		{"radius", "a.json", `{"radius":99,"dark":` + okColors + `}`, "radius"},
		{"opacity 要玻璃", "a.json", `{"opacity":0.5,"dark":` + okColors + `}`, "opacity"},
		{"少一個顏色", "a.json", `{"dark":{"background":"#000000"}}`, "surface"},
		{"注入", "a.json", with("#ffe600", "red;} body{display:none"), "#rrggbb"},
		{"不開放的顏色", "a.json", with("accent", "danger"), "danger"},
		{"字看不清楚", "a.json", with("#e6f4f7", "#445566"), "太接近"},
		{"深色底太亮", "a.json", with("#04121a", "#888888"), "太亮"},
		{"淺色底太暗", "a.json", `{"light":` + okColors + `}`, "太暗"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, th := readTheme(t, tc.file, tc.body)
			if tc.want == "" {
				if th.Error != "" || th.CSS == "" || len(p.Unsupported) != 0 {
					t.Fatalf("theme=%+v unsupported=%v", th, p.Unsupported)
				}
			} else if !strings.Contains(th.Error, tc.want) || th.CSS != "" || len(p.Unsupported) == 0 {
				t.Fatalf("error=%q css=%q，應含 %q", th.Error, th.CSS, tc.want)
			}
		})
	}
}

// 主色再亮，白字按鈕與次要文字都要看得清楚。
func TestThemeKeepsContrast(t *testing.T) {
	for _, tc := range []struct {
		mode string
		in   map[string]string
	}{
		{"dark", map[string]string{"background": "#04121a", "surface": "#0b1f2a", "text": "#e6f4f7", "accent": "#ffe600"}},
		{"dark", map[string]string{"background": "#000000", "surface": "#111111", "text": "#ffffff", "accent": "#101010"}},
		{"light", map[string]string{"background": "#ffffff", "surface": "#ffffff", "text": "#222222", "accent": "#fffacd"}},
	} {
		vars, err := themeVars(tc.in, tc.mode == "light", false)
		if err != nil {
			t.Fatal(err)
		}
		rgb := func(name string) lab {
			for _, v := range vars {
				var r, g, b int
				if rest, ok := strings.CutPrefix(v, name+": "); ok {
					if _, err := fmt.Sscan(rest, &r, &g, &b); err != nil {
						t.Fatal(err)
					}
					return parseHex(fmt.Sprintf("#%02x%02x%02x", r, g, b))
				}
			}
			t.Fatalf("缺 %s", name)
			return lab{}
		}
		if r := contrast(rgb("--violet-600"), lab{l: 1}); r < 4.5 {
			t.Errorf("%v 白字按鈕對比 %.2f", tc.in, r)
		}
		for _, name := range []string{"--violet-400", "--gray-400"} {
			for _, bg := range []string{"--gray-950", "--gray-900", "--gray-800"} {
				if r := contrast(rgb(name), rgb(bg)); r < 4.4 {
					t.Errorf("%v %s 對 %s 對比 %.2f", tc.in, name, bg, r)
				}
			}
		}
	}
}
