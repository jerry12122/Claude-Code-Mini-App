## 1. 先確認

- [x] 1.1 依設計「用 hook 加 dontAsk 擋工具」與「沿用主對話的模型與帳號」，用正式回合的完整參數（權限詢問 MCP、專屬指令、使用者設定、會話自訂的 CLI 參數）在隔離環境實測：寫檔與執行指令都被擋、快取讀取佔輸入 90% 以上、`disableAllHooks` 能否被 `--settings` 蓋回。每項至少三次。驗證：結果與次數寫回 design.md 的 Context；若快取或阻擋不成立，停下來回報再改設計。

## 2. 後端

- [x] 2.1 Claude 與 Codex runner 能回答側問：依設計「用分叉且不落地的子進程」啟動並回傳完整答案，能力依設計「能力宣告放在 agent 層」由可選介面判斷。對應需求「Side question cannot use tools」。驗證：`internal/claude` 測試固定 argv 與 `--settings` 內容，`internal/codex` 測試固定分叉參數與拒絕條件；逾時與取消沿用 runner 既有的程序樹終止；`go test ./internal/arch` 通過。[after: 1.1]
- [x] 2.2 WebSocket 能收發 `side_question`、`side_question_cancel`、`side_answer`，依設計「只送回提問的畫面」。對應需求「Side question availability」「Side question result stays with the requesting view」「Side question runs beside an active turn」。驗證：`internal/ws` 測試照規格 Example 表，另測兩個連線只有一個收到、斷線與取代會取消、失敗不動佇列與會話狀態。[after: 2.1]
- [x] 2.3 側問前後的訊息數、佇列與 agent 對話 ID 不變，之後的一般回合仍續接原對話。對應需求「Side question answers from the conversation without changing it」。驗證：`internal/ws` 整合測試使用假 runner。[after: 2.2]

## 3. 介面

- [x] 3.1 Claude 與 Codex 會話的 `/` 選單出現 `/btw`，閒置與執行中送出都走側問，不會變成插話或排隊；不支援的 agent 不列出，手動輸入時提示。動手前先查 `modern-web-guidance`。驗證：`node scripts/side-question.test.cjs` 涵蓋支援、不支援、訪客、執行中與空白問題。[after: 2.2]
- [x] 3.2 浮層用原生 `<dialog>` 顯示等待、答案與錯誤，可複製，關閉即取消，焦點回到輸入框，並註明正在產生的回覆不在內。驗證：`node scripts/side-question.test.cjs`、`node scripts/dialog-focus.test.cjs`、`node scripts/frontend-layering.test.cjs` 通過；320px 與桌面寬度截圖無溢出。[after: 3.1]

## 4. 收尾

- [x] 4.1 隔離環境用真實 Claude 與 Codex 驗證：執行中側問得到答案、主任務照常完成、`bypassPermissions` 會話要求寫檔時沒有檔案產生。驗證：回報實測結果與 CLI 版本。[after: 2.3, 3.2]
- [x] 4.2 使用者看得到說明：功能文件中英文版與 CHANGELOG 寫明用法、支援的 agent、會用額度、使用者自己的 hooks 仍會執行。驗證：內容與實測一致。[after: 4.1]
