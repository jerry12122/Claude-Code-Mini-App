package agent

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// TranscriptPlace 是 CLI 對話紀錄所在：哪個帳號、哪個工作目錄。
type TranscriptPlace struct {
	Account *Account
	WorkDir string
}

// TranscriptCopier 由能把對話紀錄搬到另一個帳號／工作目錄的 runner 實作（Claude、Codex）。
// 只複製不搬移，原處的紀錄留著，切回去還能用。
type TranscriptCopier interface {
	CopyTranscript(sessionID string, from, to TranscriptPlace) error
}

// ErrTranscriptNotFound 表示找不到原本的對話紀錄檔。
var ErrTranscriptNotFound = errors.New("找不到原本的對話紀錄")

// SafeSessionFileID 檢查 provider session id 能不能直接拿來組檔名。
func SafeSessionFileID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\:`) && !strings.Contains(id, "..")
}

// CopyFile 複製一個檔案（覆蓋目的地），自動建立目錄。
func CopyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// CopyTree 複製整個目錄（只處理一般檔案與子目錄）。
func CopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return CopyFile(p, target)
	})
}

// SamePath 比對兩個路徑是否同一處（清理後比較；Windows 不分大小寫）。
func SamePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}
