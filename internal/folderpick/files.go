package folderpick

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FilePath 是頁面取回選到的檔案的網址前綴，後面接一次性的隨機代碼。
const FilePath = "/desktop-files/"

const shareTTL = 10 * time.Minute

// File 是選到的一個檔案；頁面只拿得到檔名與一次性網址，拿不到其他檔案。
type File struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type sharedFile struct {
	path    string
	expires time.Time
}

var (
	sharedMu sync.Mutex
	shared   = map[string]sharedFile{}
)

// share 為使用者剛選的檔案產生一次性網址，順便清掉過期沒取走的。
func share(path string) File {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // Go 1.24 起不會回傳錯誤
	token := hex.EncodeToString(b)
	now := time.Now()
	sharedMu.Lock()
	defer sharedMu.Unlock()
	for k, f := range shared {
		if now.After(f.expires) {
			delete(shared, k)
		}
	}
	shared[token] = sharedFile{path: path, expires: now.Add(shareTTL)}
	return File{Name: filepath.Base(path), URL: FilePath + token}
}

// OpenShared 以一次性代碼開啟檔案；代碼用過、過期或不存在都回傳 os.ErrNotExist。
func OpenShared(token string) (*os.File, error) {
	sharedMu.Lock()
	f, ok := shared[token]
	delete(shared, token)
	sharedMu.Unlock()
	if !ok || time.Now().After(f.expires) {
		return nil, os.ErrNotExist
	}
	return os.Open(f.path)
}

func (p *Picker) handleFiles(req Request) error {
	if p.ShowFiles == nil {
		p.deliver(Result{ID: req.ID, Status: StatusError})
		return nil
	}
	paths, err := p.ShowFiles(req.Multiple)
	if errors.Is(err, ErrCancelled) || (err == nil && len(paths) == 0) {
		p.deliver(Result{ID: req.ID, Status: StatusCancelled})
		return nil
	}
	if err != nil {
		p.deliver(Result{ID: req.ID, Status: StatusError})
		return err
	}
	res := Result{ID: req.ID, Status: StatusPicked}
	for _, path := range paths {
		res.Files = append(res.Files, share(path))
	}
	p.deliver(res)
	return nil
}

// FileInputScript 讓首頁所有檔案欄位改用原生選檔視窗，選到的檔案放回同一個欄位，頁面程式不必知道差別。
// 以系統管理員身分執行時才注入：WebView2 在這種情況會直接取消自己的選檔視窗，按附件按鈕就像沒反應。
// 須在 BridgeScript 之後執行；沒有 bridge 的頁面不會動作。
const FileInputScript = `(function () {
  var bridge = window.__desktopFolderPicker;
  if (!bridge || window.__desktopFileInputs) return;
  window.__desktopFileInputs = true;
  function fail() {
    if (typeof showToast === "function") showToast("無法讀取選取的檔案，請再試一次", { error: true, duration: 3000 });
  }
  document.addEventListener("click", function (e) {
    var input = e.target;
    if (!(input instanceof HTMLInputElement) || input.type !== "file" || input.disabled) return;
    e.preventDefault();
    bridge.pickFiles(input.multiple).then(function (r) {
      if (r.status === "busy") return null;
      if (r.status === "error") fail();
      if (r.status !== "picked") { input.dispatchEvent(new Event("cancel", { bubbles: true })); return null; }
      return Promise.all(r.files.map(function (f) {
        return fetch(f.url).then(function (res) {
          if (!res.ok) throw new Error(String(res.status));
          return res.blob();
        }).then(function (b) { return new File([b], f.name, { type: b.type }); });
      })).then(function (files) {
        var dt = new DataTransfer();
        files.forEach(function (f) { dt.items.add(f); });
        input.files = dt.files;
        input.dispatchEvent(new Event("change", { bubbles: true }));
      });
    }).catch(function () {
      fail();
      input.dispatchEvent(new Event("cancel", { bubbles: true }));
    });
  }, true);
})();`
