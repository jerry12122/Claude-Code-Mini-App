# 額度用完卡片：改成「用另一個帳號開新會話」，不再切換既有會話的帳號

狀態：規劃中。卡片要怎麼改，使用者沒有明講；第 3 節是依使用者已做的決定推出來的建議，使用者不同意的話以使用者為準。

> **這份文件夠開工。** 需求在第 1 節，現況在第 2 節，建議做法在第 3 節，驗收在第 4 節。細節由實作者自己判斷。

## 1. 使用者已經決定的（見 `docs/plan/todo/agent-accounts.md`「規則」）

- 2026-12-21：同一個會話在不同帳號的對話紀錄不相通，既有會話不能切換帳號，帳號只在新建會話時選。
- 2026-12-21：既有會話的「切換啟動設定」整個拿掉。
- 2026-12-22：既有會話加回唯讀的帳號顯示（只顯示、不能切）。

不一致的地方：額度用完時跳出的提醒卡，按鈕還是「切到『某帳號』繼續」，按下去會把**既有會話**換到另一個帳號（`agent-accounts.md` 寫著「是否一起拿掉待決定」）。這和「既有會話不能切換帳號」衝突。

目標：額度用完時，使用者仍然可以一鍵換個帳號把事情做下去，但做法是開新會話，既有會話的帳號不變。

## 2. main 上目前的樣子（2026-12-23，main = `8e6acce`）

- 後端發卡：`internal/ws/account_offer.go`。額度窗用完時 `buildAccountOffer` 列出同一個 agent、不是目前這個、已登入的其他帳號，廣播 `account_switch_offer`（`accountOffer`：`account`、`label`、`window`、`resets_at`、`resend_text`、`candidates`）。
- 前端卡片：`internal/static/js/chat/AccountSwitchCard.js`，在 `ChatView.js` 約第 1391 行掛上。按鈕呼叫 `POST /sessions/:id/launch`，body `{ agent_profile, carry: true }`；成功後重送失敗的訊息（`resend_text`）或 `queue_resume`。
- 切換 API：`internal/api/agent_profiles.go` 的 `ChangeLaunch` → `internal/ws/launch.go` 的 `ChangeLaunch`。會把 Claude 的 transcript 複製到新帳號的設定目錄（`copyTranscript`），複製不成就清掉 provider session、下一輪附最近對話摘錄。註解寫明現在只給這張卡用。路由在 `internal/server/routes.go` 第 167 行。
- 已有的「開新會話接手」做法可以照抄：
  - `ChatView.js` 的 `openHandoffComposer`（約第 997 行）用 `onOpenComposer({...})` 帶入名稱、工作目錄、agent、權限、模型、effort、專屬指令，以及 `buildHandoffDraftMessage`（`hooks/forwardPrompt.js`）組出的接手訊息草稿。
  - 新建表單 `hooks/useNewSessionForm.js` 的預設值接受 `profile`（帳號）。
- 會用到卡片的測試：`scripts/compact-ui.harness.cjs`、`scripts/image-receipt-ui.test.cjs`。

## 3. 建議做法

- 卡片文字改成「「A」帳號的 5 小時額度用完了，X 恢復」，按鈕改成「用「B」開新會話接手」（每個候選帳號一顆，保留已用百分比），加上「先不要」。
- 按下去打開新建會話，預填：同一個 agent、工作目錄、權限、模型、effort、專屬指令，帳號選 B，名稱「原名（接手）」，訊息是接手草稿（最近對話摘錄加上沒送出的那則 `resend_text`）。使用者確認後才建立並送出，原會話不動。
- 新會話建立成功後，原會話的佇列與額度自動續跑維持原樣（使用者可能還想等額度恢復），不要自動刪掉或改原會話。這點實作者可以判斷，PR 說明寫清楚。
- `POST /sessions/:id/launch` 沒有別的使用者之後就拿掉（連同 `ws.ChangeLaunch`、`copyTranscript`、`launchExcerpt` 裡只為它存在的程式與測試）。拿掉前用 grep 確認 MCP、Telegram、設定頁都沒在用。
- 更新 `docs/plan/todo/agent-accounts.md` 規則段落那兩行（「`/launch` 仍接受 `agent_profile`」「只留給額度用完的切換卡」），改成新的做法。
- 只有一個帳號、或沒有其他已登入帳號時照現在一樣不發卡。

## 4. 驗收

- 額度用完時卡片出現，按鈕文字是開新會話，不是切換。
- 按下去出現新建會話，帳號是選的那個，其他設定和接手訊息都預填好；取消的話什麼都沒變。
- 建立後新會話用新帳號跑，原會話的帳號、對話紀錄、標題列的唯讀帳號顯示都沒變。
- `POST /sessions/:id/launch` 拿掉後回 404（或照實作者的選擇），前端沒有任何地方再打它。
- 相關 Go 測試、前端測試（含上面兩支用到卡片的）與 CI 全綠。

## 5. 交付規則

一支 PR，從 main 開分支，不改版本號，不合併。細節由實作者判斷，PR 說明寫出做了哪些選擇。只有做法會違反第 1 節的決定時才問使用者。
