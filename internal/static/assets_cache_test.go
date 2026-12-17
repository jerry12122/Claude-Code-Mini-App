package static

import (
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gofiber/fiber/v2"
)

// assetVersionQueryRe 對應 versionAssets 加在資源網址後的 ?v=<16 位十六進位>。
var assetVersionQueryRe = regexp.MustCompile(`\?v=[0-9a-f]{16}`)

func TestVersionAssets(t *testing.T) {
	fsys := fstest.MapFS{
		"js/vendor/x.js":  {Data: []byte("vendor")},
		"js/vendor/a.css": {Data: []byte("css")},
	}
	html := []byte(`<head><script src="./js/vendor/x.js"></script><link rel="stylesheet" href="./js/vendor/a.css">` +
		`<script src="./js/vendor/missing.js"></script><script src="./js/vendor/x.js?keep=1"></script></head>` +
		`<body><script defer src="./js/app.bundle.js"></script><a href="./favicon.ico"></a></body>`)

	out := string(versionAssets(html, fsys, []byte("bundle"), true))
	for _, want := range []string{
		`src="./js/vendor/x.js?v=` + assetVersion([]byte("vendor")) + `"`,
		`href="./js/vendor/a.css?v=` + assetVersion([]byte("css")) + `"`,
		`src="./js/app.bundle.js?v=` + assetVersion([]byte("bundle")) + `"`,
		`src="./js/vendor/missing.js"`,  // 讀不到的檔案維持原網址
		`src="./js/vendor/x.js?keep=1"`, // 已帶查詢字串的不動
		`href="./favicon.ico"`,          // js/ 以外不動
	} {
		if !strings.Contains(out, want) {
			t.Errorf("改寫結果缺 %s\n%s", want, out)
		}
	}

	failed := string(versionAssets(html, fsys, nil, false))
	if !strings.Contains(failed, `src="./js/app.bundle.js"`) {
		t.Errorf("bundle 編譯失敗時不應加版本\n%s", failed)
	}
}

// TestVersionedAssetCache：production 下網址版本與內容相符才回一年快取；其他情況維持 no-cache。
func TestVersionedAssetCache(t *testing.T) {
	body := []byte("window.v = 1;")
	app := fiber.New()
	app.Use(Handler(fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><html><head></head><body></body></html>")},
		"js/app.js":  {Data: body},
	}))

	good := assetVersion(body)
	cases := []struct {
		path      string
		immutable bool
	}{
		{"/js/app.js?v=" + good, Production},
		{"/js/app.js?v=0000000000000000", false},
		{"/js/app.js", false},
		{"/?v=" + good, false},
	}
	for _, tc := range cases {
		got := get(t, app, tc.path)
		if got.status != fiber.StatusOK {
			t.Fatalf("%s: status = %d", tc.path, got.status)
		}
		want := "no-cache"
		if tc.immutable {
			want = immutableCache
		}
		if got.cacheControl != want {
			t.Errorf("%s: Cache-Control = %q，want %q", tc.path, got.cacheControl, want)
		}
	}
}
