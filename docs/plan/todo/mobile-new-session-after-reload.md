# 修正：手機重新整理後按「+」開不了新建會話

狀態：規劃中（bug）。原因還沒查到，下面第 3 節是推測。

> **這份文件夠開工。** 問題在第 1 節，相關程式在第 2 節，推測與建議做法在第 3 節，驗收在第 4 節。細節由實作者自己判斷。

## 1. 問題

2026-12-21 修 #67 時，手機版（390 寬）的 Playwright 測試發現：頁面重新整理後，按側欄搜尋框右邊的「+」，新建會話畫面沒有出來，停在會話清單。當時 main（`d8d0e12`）也一樣，所以不是 #67 造成的。

- 診斷截圖：專案檔案 `miniapp-settings-check/issue67/手機重新整理後按加號沒反應-main也一樣/390-fail.png`（按完 + 之後仍是清單畫面）。
- 只在 Playwright 看到，沒在實機重現，也沒查原因。那個測試在暫時分支上，沒有進 repo。

目標：手機版不管有沒有重新整理過，按「+」都會打開新建會話，返回鍵照常回到清單。

## 2. 相關程式（2026-12-23，main = `8e6acce`）

- `internal/static/js/app.js`
  - `openComposer`（約第 166 行）只做 `setComposerPrefill` 和 `setCreating(true)`。
  - 窄螢幕的 `renderAuthedLayout`（約第 469 行）：`creating` 為真就整頁換成 `NewSessionComposer`。
  - 第 185 行：`mobileView` 依 `creating`／`openRoomId`／`session` 算出 `'composer'`／`'room'`／`'chat'`／`'list'`，交給 `useMobileBackNav`。
- `internal/static/js/hooks/mobileBackNav.js`
  - 進到清單以外的畫面時 `history.pushState({ miniappNav: true })`。
  - 回到清單、但目前 `history.state.miniappNav` 還在時，呼叫 `consumeMobileBackEntry()` → `history.back()`，並用 `mobileBackPending` 旗標吞掉接下來那一次 `popstate`。旗標 1 秒後自動清掉。
  - `popstate` 時如果不是被吞掉的那一次、新的 `history.state` 沒有 `miniappNav`、畫面不是清單，就呼叫該畫面的「回上一層」，對新建會話就是 `closeComposer`。

## 3. 推測與建議做法

推測（未驗證，實作者先重現再決定）：

- `history.state` 在重新整理後會保留。在對話或新建畫面重新整理，回來時畫面是清單，但 `history.state.miniappNav` 還是 true，於是一載入就 `history.back()`。
- 重新整理之後，上一筆 history 屬於重新整理前的文件，`history.back()` 可能變成跨文件的導覽（整頁再載入一次），或 `popstate` 晚於 1 秒才到、旗標已經清掉。
- 這時剛好按了「+」：畫面先變成新建會話，接著那個遲到的 `popstate` 被當成使用者按返回，`closeComposer` 把它關掉；或整頁又重新載入一次。兩種看起來都是「按了沒反應」。

建議做法（起點，不是定案）：

- 先寫一個會失敗的瀏覽器測試重現：390 寬，進一個會話或打開新建畫面，`page.reload()`，回到清單後按「+」，斷言新建會話畫面出現。放進 `scripts/browser/`，並加進 `browser-tests.yml` 會跑的清單。
- 找到原因後再改。可能的方向：載入時如果 `history.state.miniappNav` 是上一份文件留下的，用 `history.replaceState` 把旗標拿掉，而不是 `history.back()`；或讓 `popstate` 只處理這份文件自己推進去的那筆（例如在 state 裡帶這次載入的識別碼）。
- 不要破壞現有的返回鍵行為：對話、工作室、新建畫面按返回回上一層；Telegram 的 BackButton；有對話框開著時返回先關對話框。

## 4. 驗收

- 新的瀏覽器測試在修正前失敗、修正後通過，CI 全綠。
- 手機版：重新整理後按「+」打開新建會話；在新建畫面按返回回到清單；在清單按返回照常離開 App（或回到上一頁）。
- 桌面版不受影響。
- 實機（手機瀏覽器、Telegram WebView）由使用者驗，PR 說明寫明只在 Playwright 驗過。

## 5. 交付規則

一支 PR，從 main 開分支，不改版本號，不合併。細節由實作者判斷，PR 說明寫出找到的原因和做了哪些選擇。
