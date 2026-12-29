package media

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPNG(t *testing.T, c color.Color) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	im.Set(0, 0, c)
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTurnImages(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	red, blue := testPNG(t, color.RGBA{255, 0, 0, 255}), testPNG(t, color.RGBA{0, 0, 255, 255})
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	saved := func() int { e, _ := os.ReadDir(uploadDir); return len(e) }

	var images TurnImages
	shot := write("shot.png", red)
	got := images.File(shot)
	name := strings.TrimSuffix(strings.TrimPrefix(got, "\n\n![screenshot](/uploads/"), ")\n\n")
	if data, err := os.ReadFile(filepath.Join(uploadDir, name)); err != nil || !bytes.Equal(data, red) {
		t.Fatalf("got=%q err=%v", got, err)
	}
	// 同一張圖不重複；同一個檔名換了內容要再出現一次。
	if images.File(shot) != "" || images.Base64(base64.StdEncoding.EncodeToString(red)) != "" {
		t.Error("同一輪同一張圖不該重複")
	}
	write("shot.png", blue)
	if images.File(shot) == "" {
		t.Error("改過的截圖要再顯示")
	}
	if n := saved(); n != 2 {
		t.Fatalf("存了 %d 張", n)
	}

	big := append(append([]byte{}, red...), make([]byte, maxImageBytes)...)
	for what, p := range map[string]string{
		"偽裝成圖片的文字": write("secret.png", []byte("API_KEY=123")),
		"SVG":      write("a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)),
		"空檔":       write("empty.png", nil),
		"太大":       write("big.png", big),
		"目錄":       dir,
		"不存在":      filepath.Join(dir, "none.png"),
		"相對路徑":     "shot.png",
		"空路徑":      "",
		"使用者附件":    write(filepath.Join(WorkspaceDir, "uploads", "s1", "up.png"), testPNG(t, color.White)),
	} {
		var fresh TurnImages
		if got := fresh.File(p); got != "" {
			t.Errorf("%s 不該顯示: %q", what, got)
		}
	}
	for _, b64 := range []string{"", "not-base64!!", base64.StdEncoding.EncodeToString([]byte("text"))} {
		if got := images.Base64(b64); got != "" {
			t.Errorf("%q: %q", b64, got)
		}
	}
	if n := saved(); n != 2 {
		t.Fatalf("不該多存檔，現在 %d 張", n)
	}
}
