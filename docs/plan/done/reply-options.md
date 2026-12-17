# 回答附上可點的選項

> agent 回答到最後、需要你從幾個明確做法裡挑一個時，在訊息下方附上按鈕，點一下就把那句話送出去。沒有真正的選擇時不附。

---

## 和現有「提問卡」的分工

- **工作途中要你決定**：照舊走 Claude 的 AskUserQuestion、Codex questions 模式，畫成提問卡（`chat/SessionActionCards.js`）。agent 會停下來等你回答。
- **回答結尾要你挑方向**：新的回覆選項。agent 這一輪已經結束，按鈕只是幫你少打字，你也可以照常自己打。

---

## 運作方式

1. 每輪送給 agent 時，server 附上一段規則（`internal/ws/reply_options.go` 的 `replyOptionsRule`），請它只在真的需要你挑選時，在回覆最後加上：

   ````
   ```miniapp-options
   用 SQLite 就好
   改用 Postgres
   ```
   ````

2. 前端把結尾的 `miniapp-options` 區塊從訊息內容裡拿掉，另外畫成按鈕（`hooks/replyOptions.js`、`chat/ReplyOptions.js`）。
3. 點按鈕＝把那一行原文當成下一則訊息送出，不動輸入框裡的草稿、附件和 @ 標記。
4. 原始內容照樣存在歷史裡，不新增資料表欄位。重新整理或換裝置後解析結果一樣。

### 規則怎麼送到各家 agent

| Agent | 送法 | 原因 |
| --- | --- | --- |
| Claude | `--append-system-prompt` | 每次啟動都重帶，不會在對話紀錄裡越積越多。使用者在 CLI 參數自己給了 system prompt 時改放 prompt 前面。 |
| Codex（一般） | `-c developer_instructions=` | 同上，每次 exec 都重帶。 |
| Codex questions 模式 | prompt 前面 | app-server 只在開新 thread 時讀 developer instructions。 |
| Cursor、Antigravity、Kiro ACP、Gemini | prompt 前面 | 沒有每輪的 system prompt 管道；Antigravity 一帶 system prompt 就會改走 ACP。 |

- 以 `/` 開頭的訊息是 CLI 斜線指令，前面加字會讓指令失效，這種訊息不加規則。
- Shell 模式、Telegram 會話、Room 裡的會話（PM 與成員）不加規則，也不顯示按鈕。

---

## 什麼時候該附選項

規則裡寫給 agent 的判斷標準：**這則回覆的最後一句在等使用者做決定，agent 才能往下做**。有兩種：問要不要做某件事的是非題，或請使用者從幾個明確做法裡挑一個。就算前面是在回報做完的工作，只要最後一句是這種問題也要附。拿不準就不附。

該附：

- 「（回報完上傳結果）要不要我把 prod 分支的 www 也換成正式版並 commit？」→ `好`、`先不要`
- 「要用 SQLite 還是 Postgres？」→ `用 SQLite`、`改用 Postgres`
- 「這三個測試失敗，要先修 A 還是先全部略過看 CI？」→ 兩三個具體做法
- 「我可以直接改，或先開 PR 給你看。」→ `直接改`、`先開 PR`

不該附：

- 工作做完、只是回報結果，最後沒有在問你（「已修好，測試都過了」）
- 要你自己描述的問題（「錯誤訊息是什麼？」「檔案放在哪？」）
- agent 自己就能合理判斷的小事
- 客套的「還需要什麼嗎？」

---

### 保底：agent 漏附時補「好／先不要」

附不附選項是 agent 照規則自己判斷，偶爾會漏。所以前端再加一層：回覆**沒有**選項區塊、而且**最後一段的最後一句**是是非問句時，補「好」和「先不要」兩個按鈕（`hooks/replyOptions.js` 的 `endsWithYesNoQuestion`、`replyButtonsFor`）。

- 最後一段要是一般文字段落；最後是程式碼區塊、清單、表格都不補。行內程式碼裡的問號不算。
- 那一句要以 `?` 或 `？` 結尾（後面的括號、引號、粗體符號會先去掉）。中間段落的問句不看。
- 那一句有「什麼、哪、怎麼、怎樣、如何、為什麼、為何、多少、誰、還是、或是、或者」或英文 what/which/how/why/where/when/who/or，代表要你描述或挑做法，「好／先不要」答不了，不補。
- agent 附了區塊（就算是空的或串流中還沒收尾）就不補。
- 伺服器在 sync 帶 `reply_options`：會話不適用（Shell、Telegram、Room）時不帶，前端不補；設定關掉時帶 `false`，前端也不補。設定頁存檔後，已開著的聊天頁跟著更新；訪客不帶。

## 按鈕什麼時候出現

只畫在**時間軸最後一則 agent 回覆**，而且同時符合：

- 回覆已經結束（不在串流、會話是 IDLE）
- 你可以操作這個會話（不是唯讀分享、沒被別人佔用）
- 選項區塊已經完整收尾（串流中途不會閃出半個區塊，也不畫按鈕）

只要你送出下一則（點按鈕或自己打）、或 agent 又回了一則，舊按鈕自然消失，等於「已回答」。斷線時按鈕變灰。

格式容錯：`~~~` 圍欄、CRLF、行首的 `-`、`1.` 都可以；最多 6 個、重複的只留一個、單行超過 200 字的丟掉。不在訊息結尾的同名區塊不處理。

---

## 設定

設定 → Agent →「回答附上可點的選項」，預設開。存在 general settings 的 `replyOptionsDisabled`（存關閉旗標，舊設定檔沒這個欄位就等於開）。關掉之後下一輪起不再附規則；已經畫出來的最後一則按鈕會留到下一則回覆。

---

## 實作清單

- [x] `internal/ws/reply_options.go` — 規則、各 agent 送法、哪些會話不加
- [x] `internal/db/general_settings.go` — `ReplyOptionsDisabled`
- [x] `internal/static/js/hooks/replyOptions.js` — 解析結尾區塊、從內容中拿掉
- [x] `internal/static/js/chat/ReplyOptions.js` — 按鈕
- [x] `chat/ChatView.js` — 只在最後一則可操作的回覆顯示，點了直接送出
- [x] `ui/SettingsModal.js` — 開關
- [x] Go 與 node 測試（`reply_options_test.go`、`scripts/reply-options.test.cjs`）
- [x] 保底「好／先不要」與 sync 的 `reply_options`

## 之後可以考慮

- 輪數很多時，prompt 前置的 agent 每輪都帶一段規則，對話紀錄會多一些字；若影響明顯，可改成只在新對話或每隔幾輪帶一次。
