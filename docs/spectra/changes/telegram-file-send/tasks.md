## 1. 傳送

- [x] 1.1 `internal/tg` 能以 multipart 把一個檔案送到 sendDocument，保留檔名與說明文字；任何回傳的錯誤字串都不含 bot token。驗證：對本機假 HTTP 伺服器的測試，含非 200 回應與連線失敗兩例。對應需求「Failures never expose the bot token」；設計「一律用 sendDocument」「bot token 不外漏」。

## 2. MCP 工具

- [x] 2.1 `send_telegram_file` 依規格拒絕範圍外路徑（含符號連結）、空檔、超過 50 MB、過長說明，通過者交給傳送函式並回傳檔名、大小、sha256。驗證：`internal/mcp` 表格測試，用假傳送函式確認被拒時沒有呼叫。對應需求「Agent can send a session file to the owner over Telegram」「Only session files within limits are sendable」；設計「路徑與大小」。[after: 1.1]
- [x] 2.2 收件人依預設通知對象、唯一白名單使用者的順序決定，決定不出來就失敗；設定頁改預設對象後立即生效。驗證：`internal/mcp` 測試涵蓋三種情況。對應需求「The server chooses the recipient」；設計「收件人順序」。[after: 2.1]
- [x] 2.3 成功後會話多一則 system 訊息且畫面收到廣播，不啟動 agent。驗證：`internal/mcp` 測試檢查訊息與會話狀態。對應需求「Deliveries are recorded in the session」；設計「傳送紀錄」。[after: 2.1]
- [x] 2.4 kiro 唯讀模式呼叫不到 `send_telegram_file`。驗證：在既有的 kiro 唯讀測試加上這個工具。對應設計「授權」。[after: 2.1]

## 3. 收尾

- [x] 3.1 用真的 bot 在隔離環境傳一個小檔與一個接近 50 MB 的檔案，手機確認收得到且內容一致；CHANGELOG 加上說明。驗證：回報比對的 sha256。[after: 2.2, 2.3]
