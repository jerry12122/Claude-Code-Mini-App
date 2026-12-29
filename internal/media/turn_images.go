package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// TurnImages 把一輪裡 agent 看過或產生的圖片轉成 markdown。同一張圖只出現一次：
// agent 常會先產生圖，再打開同一張檢查。零值可用；不能同時從多個 goroutine 呼叫。
type TurnImages struct{ seen map[[sha256.Size]byte]bool }

// File 收下本機的圖片檔，回傳要接進回覆的 markdown。不是圖片、讀不到、本輪已出現過，
// 或是使用者自己上傳的附件（訊息上已經有了）時回空字串。
func (t *TurnImages) File(path string) string {
	if !filepath.IsAbs(path) || isUserUpload(path) {
		return ""
	}
	// 先確認是一般檔案才開啟，避免卡在管線或裝置上。
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	// 看內容，不看副檔名：這個路徑會被公開讀取，不能讓別種檔案混進去。
	mediaType := http.DetectContentType(head[:n])
	if extByMediaType[mediaType] == "" {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(io.MultiReader(bytes.NewReader(head[:n]), f), maxImageBytes+1))
	if err != nil {
		slog.Info("[media] 圖片讀取失敗", "err", err)
		return ""
	}
	return t.add(mediaType, data)
}

// Base64 收下工具直接回傳的圖片內容，其餘同 File。
func (t *TurnImages) Base64(b64 string) string {
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		slog.Info("[media] 圖片解碼失敗", "err", err)
		return ""
	}
	return t.add(http.DetectContentType(data), data)
}

func (t *TurnImages) add(mediaType string, data []byte) string {
	sum := sha256.Sum256(data)
	if t.seen[sum] {
		return ""
	}
	ext := extByMediaType[mediaType]
	if ext == "" {
		return ""
	}
	url, err := saveImage(ext, data)
	if err != nil {
		slog.Info("[media] 圖片存檔失敗", "err", err)
		return ""
	}
	if t.seen == nil {
		t.seen = map[[sha256.Size]byte]bool{}
	}
	t.seen[sum] = true
	return fmt.Sprintf("\n\n![screenshot](%s)\n\n", url)
}

func isUserUpload(path string) bool {
	root, err := filepath.Abs(filepath.Join(WorkspaceDir, "uploads"))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
