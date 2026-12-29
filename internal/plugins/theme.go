package plugins

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Theme 是 themes/<檔名>.json。Error 非空＝不能用，其餘欄位只有 ID 與 Name 可信。
type Theme struct {
	ID     string   `json:"id"` // 外掛名稱/檔名
	Name   string   `json:"name"`
	Base   string   `json:"base"`
	Modes  []string `json:"modes"`
	Radius bool     `json:"radius"`
	CSS    string   `json:"css"`
	Error  string   `json:"error,omitempty"`
}

type themeFile struct {
	Name    string            `json:"name"`
	Base    string            `json:"base"`
	Radius  *float64          `json:"radius"`
	Opacity *float64          `json:"opacity"`
	Dark    map[string]string `json:"dark"`
	Light   map[string]string `json:"light"`
}

const maxThemeRadius, maxThemeName = 28, 40

var (
	hexColor     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	themeBases   = []string{"default", "apple", "glass"}
	themeFields  = []string{"name", "base", "radius", "opacity", "dark", "light"}
	colorKeys    = []string{"background", "surface", "text", "accent", "glow1", "glow2", "glow3"}
	requiredKeys = colorKeys[:4]
)

func (p *Plugin) readThemes() {
	files, _ := filepath.Glob(filepath.Join(p.Root, "themes", "*.json"))
	for _, path := range files {
		stem := strings.TrimSuffix(filepath.Base(path), ".json")
		t := Theme{ID: p.Name + "/" + stem, Name: stem}
		err := errors.New("檔名只能用小寫英文、數字與 -")
		if namePattern.MatchString(stem) {
			err = t.read(path)
		}
		if err != nil {
			t.Error = err.Error()
			p.unsupported("themes/%s（%s）", filepath.Base(path), t.Error)
		}
		p.Themes = append(p.Themes, t)
	}
}

func (t *Theme) read(path string) error {
	var keys map[string]any
	var f themeFile
	if err := readJSON(path, &keys); err != nil {
		if errors.Is(err, fs.ErrPermission) || os.IsNotExist(err) {
			return errors.New("讀不到檔案")
		}
		return errors.New("不是有效的 JSON")
	}
	for k := range keys {
		if !slices.Contains(themeFields, k) {
			return fmt.Errorf("不認得的欄位 %q", k)
		}
	}
	if err := readJSON(path, &f); err != nil {
		return errors.New("欄位的型別不對")
	}
	if name := strings.TrimSpace(f.Name); name != "" {
		if utf8.RuneCountInString(name) > maxThemeName {
			return fmt.Errorf("name 最多 %d 個字", maxThemeName)
		}
		t.Name = name
	}
	if t.Base = f.Base; t.Base == "" {
		t.Base = "default"
	}
	if !slices.Contains(themeBases, t.Base) {
		return errors.New("base 只能是 default、apple 或 glass")
	}
	if f.Radius != nil && (*f.Radius < 0 || *f.Radius > maxThemeRadius) {
		return fmt.Errorf("radius 要在 0 到 %d 之間", maxThemeRadius)
	}
	if f.Opacity != nil && (t.Base != "glass" || *f.Opacity < 0.3 || *f.Opacity > 1) {
		return errors.New("opacity 只能用在 base 為 glass 的主題，範圍 0.3 到 1")
	}
	if f.Dark == nil && f.Light == nil {
		return errors.New("dark 和 light 至少要有一個")
	}
	var css strings.Builder
	for _, m := range []struct {
		name   string
		colors map[string]string
	}{{"dark", f.Dark}, {"light", f.Light}} {
		if m.colors == nil {
			continue
		}
		vars, err := themeVars(m.colors, m.name == "light", t.Base == "glass")
		if err != nil {
			return fmt.Errorf("%s 的 %w", m.name, err)
		}
		if f.Opacity != nil {
			vars = append(vars, "--pack-glass-alpha: "+num(*f.Opacity))
		}
		// 選擇器的權重和 skins.css 的淺色玻璃區塊相同，靠排在它後面勝出。
		fmt.Fprintf(&css, "html[data-pack][data-theme=\"%s\"] { %s; }\n", m.name, strings.Join(vars, "; "))
		t.Modes = append(t.Modes, m.name)
	}
	if f.Radius != nil {
		t.Radius = true
		fmt.Fprintf(&css, "html[data-pack] { --pack-radius: %spx; }\n", num(*f.Radius))
	}
	t.CSS = css.String()
	return nil
}

// themeVars 由四個必填顏色推出整套變數。輸出全部由數字組成，主題檔的字串不會進到 CSS。
func themeVars(in map[string]string, light, glass bool) ([]string, error) {
	c := map[string]lab{}
	for k, v := range in {
		if !slices.Contains(colorKeys, k) {
			return nil, fmt.Errorf("%q 不是可以設定的顏色", k)
		}
		if !hexColor.MatchString(v) {
			return nil, fmt.Errorf("%s 要寫成 #rrggbb", k)
		}
		c[k] = parseHex(v)
	}
	for _, k := range requiredKeys {
		if _, ok := c[k]; !ok {
			return nil, fmt.Errorf("%s 沒有填", k)
		}
	}
	bg, surface, text := c["background"], c["surface"], c["text"]
	// 警告、危險、執行中這些狀態色不開放改，它們是照深底或淺底配的；底色跑到中間會看不清楚。
	for _, k := range requiredKeys[:2] {
		if light && c[k].l < 0.9 {
			return nil, fmt.Errorf("%s 太暗，淺色主題的底色要更亮", k)
		}
		if !light && c[k].l > 0.32 {
			return nil, fmt.Errorf("%s 太亮，深色主題的底色要更暗", k)
		}
	}
	raised, active := surface.mix(text, .08), surface.mix(text, .15)
	for _, on := range []lab{bg, surface, active} {
		if r := contrast(text, on); r < 7 {
			return nil, fmt.Errorf("text 和底色太接近（對比 %.1f，至少要 7）", r)
		}
	}
	// 次要文字往 text 靠，直到在最不利的底色上也有 4.5:1。
	readable := func(x lab) lab {
		for range 20 {
			if min(contrast(x, bg), contrast(x, surface), contrast(x, active)) >= 4.5 {
				break
			}
			x = x.mix(text, .15)
		}
		return x
	}
	white, black := lab{l: 1}, lab{}
	fill := c["accent"]
	for contrast(fill, white) < 4.7 {
		fill = fill.mix(black, .04)
	}
	accentText := readable(c["accent"])

	var out []string
	ok := func(name string, x lab) { out = append(out, "--ra-"+name+": "+x.oklch()) }
	ok("bg", bg)
	ok("sunken", lab{max(0, bg.l-.02), bg.a, bg.b})
	ok("card", surface)
	ok("raised", raised)
	ok("active", active)
	ok("line-soft", surface.mix(text, .07))
	ok("line", surface.mix(text, .15))
	ok("line-strong", surface.mix(text, .25))
	ok("thumb", surface.mix(text, .3))
	dim := []float64{.08, .2, .28, .38}
	if glass { // 玻璃底下透著顏色，次要文字要更清楚
		dim = []float64{.08, .14, .2, .26}
	}
	ok("t1", text)
	for i, d := range dim {
		ok("t"+strconv.Itoa(i+2), readable(text.mix(bg, d)))
	}
	ok("accent-text", accentText)
	ok("brand", fill)
	ok("primary", fill)
	ok("primary-hover", fill.mix(black, .1))

	// Tailwind 的灰階與主色也要跟著換；灰階從底色排到文字色，深淺兩種都成立。
	for i, step := range []int{950, 900, 800, 700, 600, 500, 400, 300, 200, 100, 50} {
		x := []lab{bg, surface, raised, surface.mix(text, .22), surface.mix(text, .34), surface.mix(text, .5),
			readable(text.mix(bg, .28)), text.mix(bg, .14), text.mix(bg, .07), text, text}[i]
		for _, name := range []string{"gray", "slate"} {
			out = append(out, fmt.Sprintf("--%s-%d: %s", name, step, x.rgb()))
		}
	}
	for i, step := range []int{100, 200, 300, 400} {
		out = append(out, fmt.Sprintf("--violet-%d: %s", step, accentText.mix(text, []float64{.7, .45, .2, 0}[i]).rgb()))
	}
	out = append(out, "--violet-500: "+fill.rgb(), "--violet-600: "+fill.rgb())

	if glass {
		out = append(out, "--pack-glass: "+raised.oklch(), "--pack-glass-thick: "+surface.oklch())
		for _, k := range colorKeys[4:] {
			x, set := c[k]
			if !set {
				continue
			}
			if light { // 光暈就在文字底下，太暗或太亮都會蓋掉字
				x.l = max(x.l, .84)
			} else {
				x.l = min(x.l, .45)
			}
			out = append(out, "--pack-"+k+": "+x.oklch())
		}
	}
	return out, nil
}

// lab 是 OKLab 顏色；畫面的變數用 oklch，在同一個空間裡混色才不會變髒。
type lab struct{ l, a, b float64 }

func parseHex(s string) lab {
	v, _ := strconv.ParseUint(s[1:], 16, 32)
	lin := func(shift uint) float64 {
		x := float64(v>>shift&255) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	r, g, b := lin(16), lin(8), lin(0)
	l := math.Cbrt(.4122214708*r + .5363325363*g + .0514459929*b)
	m := math.Cbrt(.2119034982*r + .6806995451*g + .1073969566*b)
	s2 := math.Cbrt(.0883024619*r + .2817188376*g + .6299787005*b)
	return lab{.2104542553*l + .793617785*m - .0040720468*s2, 1.9779984951*l - 2.428592205*m + .4505937099*s2, .0259040371*l + .7827717662*m - .808675766*s2}
}

func (x lab) mix(y lab, t float64) lab {
	return lab{x.l + (y.l-x.l)*t, x.a + (y.a-x.a)*t, x.b + (y.b-x.b)*t}
}

func (x lab) linear() [3]float64 {
	l := math.Pow(x.l+.3963377774*x.a+.2158037573*x.b, 3)
	m := math.Pow(x.l-.1055613458*x.a-.0638541728*x.b, 3)
	s := math.Pow(x.l-.0894841775*x.a-1.291485548*x.b, 3)
	out := [3]float64{4.0767416621*l - 3.3077115913*m + .2309699292*s, -1.2684380046*l + 2.6097574011*m - .3413193965*s, -.0041960863*l - .7034186147*m + 1.707614701*s}
	for i := range out {
		out[i] = min(1, max(0, out[i]))
	}
	return out
}

func (x lab) rgb() string {
	var out [3]string
	for i, v := range x.linear() {
		if v <= .0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - .055
		}
		out[i] = strconv.Itoa(int(math.Round(v * 255)))
	}
	return strings.Join(out[:], " ")
}

func (x lab) oklch() string {
	h := math.Atan2(x.b, x.a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return num(x.l) + " " + num(math.Hypot(x.a, x.b)) + " " + num(h)
}

// contrast 是 WCAG 的對比值。
func contrast(x, y lab) float64 {
	lum := func(c lab) float64 {
		v := c.linear()
		return .2126*v[0] + .7152*v[1] + .0722*v[2] + .05
	}
	a, b := lum(x), lum(y)
	return max(a, b) / min(a, b)
}

func num(v float64) string { return strconv.FormatFloat(math.Round(v*1e4)/1e4, 'f', -1, 64) }
