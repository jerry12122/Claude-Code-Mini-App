// Package folderpick 讓桌面視窗的首頁開啟系統的資料夾選擇視窗，把選到的路徑回給頁面。
//
// 桌面版的視窗一定連到自己啟動的本機伺服器（見 cmd/desktop），所以選到的資料夾就在伺服器這台電腦上。
// 一般瀏覽器、Telegram 與分享頁沒有 bridge，維持手動輸入路徑。
//
// 本套件不依賴 Wails：訊息驗證、注入腳本與「同時只開一個視窗」的協調都在這裡，
// 真正開視窗的函式由 cmd/desktop 注入，方便在非 Windows 平台測試。
package folderpick

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MessagePrefix 是前端 → Go 的 raw message 前綴，後面接一個 JSON 物件 {"id":1,"dir":"..."}。
const MessagePrefix = "pick-folder:"

const (
	maxMessageBytes = 8192 // 整則訊息上限；路徑上限另外限制
	maxDirBytes     = 4096 // 前端截在 1024 個字，中文路徑以 UTF-8 計最多約 3 KB
)

// Result.Status 的值。
const (
	StatusPicked    = "picked"    // 選了資料夾，Path 有值
	StatusCancelled = "cancelled" // 使用者按了取消
	StatusBusy      = "busy"      // 已經有一個選擇視窗開著
	StatusError     = "error"     // 視窗開不起來
)

var (
	// ErrUntrusted 表示訊息不是來自主視窗的頂層首頁。
	ErrUntrusted = errors.New("folderpick: untrusted message")
	// ErrBadRequest 表示訊息格式不對（前綴、JSON、id 或路徑長度）。
	ErrBadRequest = errors.New("folderpick: bad request")
	// ErrCancelled 由開視窗的函式回傳，表示使用者取消。
	ErrCancelled = errors.New("folderpick: cancelled")
)

// Request 是頁面要求開視窗的內容。Dir 只當作視窗一開始停留的位置，不影響其他行為。
// Files 為 true 時改選檔案（見 files.go），Multiple 表示可以選多個。
type Request struct {
	ID       int    `json:"id"`
	Dir      string `json:"dir"`
	Files    bool   `json:"files"`
	Multiple bool   `json:"multiple"`
}

// Result 會以事件送回頁面，ID 對應 Request.ID。
type Result struct {
	ID     int    `json:"id"`
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
	Files  []File `json:"files,omitempty"`
}

// Inbound 是桌面端收到的一則原始訊息與其來源（來自 Wails OriginInfo 與視窗名稱）。
// Origin、TopOrigin 在 Windows 上是送出訊息那一頁的完整網址。
type Inbound struct {
	Message   string
	Window    string
	Origin    string
	TopOrigin string
}

// IsMessage 判斷訊息是否屬於本功能。
func IsMessage(msg string) bool { return strings.HasPrefix(msg, MessagePrefix) }

// Authorize 確認訊息來自主視窗、頂層頁面、且是本機伺服器的首頁（路徑 "/"），再解析內容。
//
// 首頁允許帶查詢字串：首次設定精靈的網址是 "/?setup=<token>"。分享頁在 /share/ 底下，會被拒絕。
// Windows 上 Wails 不設定 IsMainFrame，所以用 Origin == TopOrigin 近似「頂層頁面」。
func Authorize(homeURL string, in Inbound) (Request, error) {
	if in.Window != "main" || in.Origin == "" || in.Origin != in.TopOrigin {
		return Request{}, ErrUntrusted
	}
	if !isHomePage(homeURL, in.Origin) {
		return Request{}, ErrUntrusted
	}
	if !IsMessage(in.Message) || len(in.Message) > maxMessageBytes {
		return Request{}, ErrBadRequest
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimPrefix(in.Message, MessagePrefix)))
	dec.DisallowUnknownFields()
	var req Request
	if err := dec.Decode(&req); err != nil || dec.More() {
		return Request{}, ErrBadRequest
	}
	if req.ID <= 0 || len(req.Dir) > maxDirBytes {
		return Request{}, ErrBadRequest
	}
	return req, nil
}

// isHomePage 只接受與 homeURL 相同 scheme/host、路徑為根目錄、沒有 userinfo 的頁面。
func isHomePage(homeURL, page string) bool {
	home, err := url.Parse(homeURL)
	if err != nil || home.Scheme == "" || home.Host == "" {
		return false
	}
	u, err := url.Parse(page)
	if err != nil {
		return false
	}
	return u.Scheme == home.Scheme && u.Host == home.Host && u.User == nil &&
		(u.Path == "" || u.Path == "/")
}

// InitialDir 把頁面帶來的路徑轉成視窗一開始停留的資料夾：
// 可用 ~/ 開頭；不是絕對路徑或不是既有資料夾時回傳空字串（讓系統自己決定）。
func InitialDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, dir[1:])
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	return filepath.Clean(dir)
}

// Picker 協調頁面請求與開視窗：同一時間只開一個視窗，其餘請求立刻回 busy。
type Picker struct {
	home    func() string                    // 目前首頁網址（設定精靈完成後可能改變，所以每次重讀）
	show    func(dir string) (string, error) // 開視窗；取消時回傳 ErrCancelled
	deliver func(Result)                     // 把結果送回頁面

	// ShowFiles 開選檔視窗；取消時回傳 ErrCancelled。沒設定時選檔請求一律回 error。
	ShowFiles func(multiple bool) ([]string, error)

	mu   sync.Mutex
	busy bool
}

// New 建立 Picker。show 會在呼叫 Handle 的 goroutine 中同步執行。
func New(home func() string, show func(dir string) (string, error), deliver func(Result)) *Picker {
	return &Picker{home: home, show: show, deliver: deliver}
}

// Handle 處理一則訊息；應在獨立 goroutine 呼叫，因為會等使用者關掉視窗。
// 未通過驗證的訊息不會開視窗，也不回任何結果。
func (p *Picker) Handle(in Inbound) error {
	req, err := Authorize(p.home(), in)
	if err != nil {
		return err
	}
	p.mu.Lock()
	if p.busy {
		p.mu.Unlock()
		p.deliver(Result{ID: req.ID, Status: StatusBusy})
		return nil
	}
	p.busy = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.busy = false
		p.mu.Unlock()
	}()

	if req.Files {
		return p.handleFiles(req)
	}
	path, err := p.show(InitialDir(req.Dir))
	switch {
	case errors.Is(err, ErrCancelled):
		p.deliver(Result{ID: req.ID, Status: StatusCancelled})
	case err != nil:
		p.deliver(Result{ID: req.ID, Status: StatusError})
		return err
	case path == "":
		p.deliver(Result{ID: req.ID, Status: StatusCancelled})
	default:
		p.deliver(Result{ID: req.ID, Status: StatusPicked, Path: path})
	}
	return nil
}

// BridgeScript 回傳每次導航完成後注入的 JS。
// 只在「頂層視窗、origin 為本機伺服器、路徑為首頁、WebView2 可用」時安裝 window.__desktopFolderPicker，
// 其他頁面（分享頁、一般瀏覽器、Telegram）不會得到 bridge。Go 端仍以 Authorize 驗證每則訊息。
func BridgeScript(homeOrigin string) string {
	origin, _ := json.Marshal(homeOrigin) // 字串序列化不會失敗
	return `(function () {
  var OWNER_ORIGIN = ` + string(origin) + `;
  if (window.top !== window) return;
  if (location.origin !== OWNER_ORIGIN || location.pathname !== "/") return;
  var wv = window.chrome && window.chrome.webview;
  if (!wv || typeof wv.postMessage !== "function") return;
  if (window.__desktopFolderPicker) return;
  var seq = 0, pending = {};
  window.addEventListener("desktop-folder-picked", function (e) {
    var d = e && e.detail;
    if (!d || !Object.prototype.hasOwnProperty.call(pending, d.id)) return;
    var resolve = pending[d.id];
    delete pending[d.id];
    var r = { status: String(d.status || "error"), path: typeof d.path === "string" ? d.path : "" };
    if (Array.isArray(d.files)) r.files = d.files;
    resolve(r);
  });
  function ask(req) {
    return new Promise(function (resolve) {
      req.id = ++seq;
      pending[req.id] = resolve;
      wv.postMessage("pick-folder:" + JSON.stringify(req));
    });
  }
  Object.defineProperty(window, "__desktopFolderPicker", {
    value: Object.freeze({
      pick: function (dir) {
        return ask({ dir: typeof dir === "string" ? dir.slice(0, 1024) : "" });
      },
      pickFiles: function (multiple) {
        return ask({ files: true, multiple: !!multiple });
      }
    })
  });
  window.dispatchEvent(new CustomEvent("desktop-folder-bridge"));
})();`
}

// ResultScript 回傳把結果以 desktop-folder-picked 事件送回頁面的 JS。沒有 bridge 的頁面不會派發。
func ResultScript(r Result) string {
	raw, _ := json.Marshal(r) // 只含可序列化欄位，不會失敗
	return `(function () {
  if (!window.__desktopFolderPicker) return;
  window.dispatchEvent(new CustomEvent("desktop-folder-picked", { detail: ` + string(raw) + ` }));
})();`
}
