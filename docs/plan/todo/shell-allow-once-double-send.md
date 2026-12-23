# 修正：Shell「允許一次」連點會送兩次並把指令中止

狀態：規劃中（bug）。

> **這份文件夠開工。** 問題在第 1 節，原因在第 2 節，建議做法在第 3 節，驗收在第 4 節。細節由實作者自己判斷。

## 1. 問題

`docs/plan/todo/ux-feedback.md` 第 8 節（2026-11-18 驗證紀錄）：

> 2.1 連點允許｜未通過：同步連點兩次會送出兩次 `shell_allow_once`。第二次進入允許處理時會取消剛啟動的指令，結果是「已中止」，不是只執行一次

目標：不管前端送了幾次，同一個待確認的 Shell 指令只執行一次，不會被第二次請求中止。

## 2. main 上目前的樣子（2026-12-23，main = `8e6acce`）

### 前端（`internal/static/js/chat/SessionActionCards.js`）

- `sendShellConfirm` 已經有同步的 `actionLock`（`useRef`）加 `shellConfirmPending`，三顆鈕按下後 disabled。這段可能是 2026-11-18 之後才加的，**前端單一分頁的同步連點可能已經擋住了**，要重測確認。
- 但 10 秒內狀態沒變會自動解鎖（`shell-confirm-timeout`），`state`／`shellRequest` 變化也會解鎖，所以前端擋不住全部的重複送出。

### 後端（真正的原因）

- `internal/ws/conn_dispatch.go`：`shell_allow_once` → `handleShellAllowExecute(false)`，`shell_allow_remember_workdir` → `handleShellAllowExecute(true)`。
- `internal/ws/conn_shell.go` 第 329 行起的 `handleShellAllowExecute`：**第一件事就是 `taskCancel(h.sessionID)`**，之後才讀 `sess.ShellPending`，沒有待確認就 return。
  - 第一次請求：清掉 `ShellPending`，`startShellGoroutine` 開始跑指令。
  - 第二次請求：先 `taskCancel` 把剛開始跑的指令殺掉，再發現 `ShellPending` 已經空了才 return。結果就是「已中止」。
- 讀 `ShellPending` 和 `clearShellPending` 之間沒有鎖，同一個會話開兩個連線（兩個分頁、手機加桌面、Telegram WebView 加瀏覽器）同時按允許，兩邊都可能讀到同一筆待確認，指令跑兩次。
- `onShellDeny`（`conn_dispatch.go` 第 156 行）也不看有沒有待確認，就把狀態設成 idle。允許後緊接著按到拒絕，正在跑的指令狀態會被蓋成閒置。

## 3. 建議做法

- **後端是主修：** 「取出待確認並清掉」做成原子動作（DB 條件更新，例如 `UPDATE … SET shell_pending='' WHERE id=? AND shell_pending=?` 看影響列數，或每個會話一把鎖），只有真的取到那一筆的請求才 `taskCancel`（如果還需要）並執行。沒取到的請求直接忽略，不殺任何東西、不改狀態。
- `onShellDeny` 同樣只在還有待確認時才清掉並設 idle。
- 前端：重測現有的 `actionLock`；如果單一分頁連點仍會送兩次，再補。不需要為了後端的修正改前端。
- `taskCancel` 在允許流程裡原本要取消的是什麼（例如殘留的回合），實作者確認後保留該有的行為。

## 4. 驗收

- Go 單元測試：同一筆待確認連續送兩次 `shell_allow_once`，指令只啟動一次、沒有被取消；兩個連線同時送，只執行一次；沒有待確認時送允許或拒絕，正在跑的指令不受影響、狀態不變。
- 瀏覽器（Playwright 或手動）：同步連點「允許一次」，`echo` 指令 exit 0，只有一則結果，沒有「已中止」。
- 「允許並記住這個目錄」同樣只執行一次、只記一次。
- 更新 `docs/plan/todo/ux-feedback.md` 第 8 節那一列的結果，與 `docs/plan/todo.md` 對應那行。
- CI 全綠。

## 5. 交付規則

一支 PR，從 main 開分支，不改版本號，不合併。細節由實作者判斷，PR 說明寫出做了哪些選擇。
