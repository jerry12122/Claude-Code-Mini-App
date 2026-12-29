package folderpick

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPickFilesSharesOnce(t *testing.T) {
	a := filepath.Join(t.TempDir(), "圖片 1.png")
	if err := os.WriteFile(a, []byte("內容"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	p := New(func() string { return home }, nil, rec.deliver)
	p.ShowFiles = func(multiple bool) ([]string, error) {
		if !multiple {
			t.Error("multiple 應照頁面要求傳入")
		}
		return []string{a}, nil
	}
	if err := p.Handle(inbound(home+"/", `{"id":3,"files":true,"multiple":true}`)); err != nil {
		t.Fatal(err)
	}
	got := rec.last(t)
	if got.Status != StatusPicked || len(got.Files) != 1 || got.Files[0].Name != "圖片 1.png" || got.Path != "" {
		t.Fatalf("result = %+v", got)
	}
	token := strings.TrimPrefix(got.Files[0].URL, FilePath)
	f, err := OpenShared(token)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "內容" {
		t.Fatalf("content = %q", b)
	}
	if _, err := OpenShared(token); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("同一代碼不能再用一次: %v", err)
	}
	shared["old"] = sharedFile{path: a, expires: time.Now().Add(-time.Second)}
	if _, err := OpenShared("old"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("過期代碼應失效: %v", err)
	}
}

func TestPickFilesCancelAndUntrusted(t *testing.T) {
	rec := &recorder{}
	opened := false
	p := New(func() string { return home }, nil, rec.deliver)
	p.ShowFiles = func(bool) ([]string, error) { opened = true; return nil, ErrCancelled }
	if err := p.Handle(inbound(home+"/share/x", `{"id":1,"files":true}`)); !errors.Is(err, ErrUntrusted) || opened {
		t.Fatalf("分享頁不能開選檔視窗: err=%v opened=%v", err, opened)
	}
	if err := p.Handle(inbound(home+"/", `{"id":2,"files":true}`)); err != nil || rec.last(t).Status != StatusCancelled {
		t.Fatalf("取消應回 cancelled: %v %+v", err, rec.last(t))
	}
}
