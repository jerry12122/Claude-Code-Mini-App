## 1. 授權請求

- [x] 1.1 每筆回合中途授權有自己的 ID，憑 ID 回答時只影響那一筆，並回報是否由這次決定；App 與 MCP 現有的回答方式不變。依設計「每次請求配一個隨機 ID」，對應需求「Answer applies to one request only」。驗證：`internal/ws` 測試涵蓋舊 ID 不影響新請求、兩端同時回答只有一個生效，並以 `-race` 執行。

## 2. Telegram

- [x] 2.1 `internal/tg` 能送出帶按鈕的純文字訊息、修改訊息、回覆按鈕提示，以及 long polling 取得按鈕回覆。依設計「用 long polling 接收」。驗證：以假的 Bot API 測試要求內容、409 與逾時，並確認錯誤訊息不含 token。
- [x] 2.2 授權通知依情況附上正確按鈕，依設計「看不到完整內容就不給允許」「App 鎖定啟用時不給允許」「只做回合中途的授權」。對應需求「Notification shows the full request before allowing」。驗證：`internal/ws` 表格測試照規格 Example，含中文與 emoji 的長度邊界。[after: 1.1, 2.1]
- [x] 2.3 請求結束後訊息改成結果並移除按鈕，包含 App 回答、中斷，以及訊息送達前就已結束。對應需求「Message reflects the outcome」。驗證：`internal/ws` 測試各情況的最後一次修改內容。[after: 2.2]
- [x] 2.4 伺服器接收按鈕回覆並交給對應請求，依設計「只認收件人本人」；開關切換即時啟停。對應需求「Only the notified user can answer」「Telegram permission buttons are opt-in」「Receiver conflicts are visible」。驗證：`internal/server` 測試涵蓋非收件人、移出白名單、重啟後的舊按鈕、409 重試與關閉後停止輪詢；`go test ./internal/arch` 通過。[after: 2.2]

## 3. 設定

- [x] 3.1 設定頁有這個開關，開啟前說明內容會經過 Telegram、App 鎖定時不能允許，並顯示接收狀態；沒有 bot token 時停用。動手前先查 `modern-web-guidance`。對應需求「Telegram permission buttons are opt-in」「Receiver conflicts are visible」。驗證：`node scripts/telegram-permission-buttons.test.cjs`、`node scripts/general-settings-ui.test.cjs`、`node scripts/frontend-layering.test.cjs` 通過。[after: 2.4]

## 4. 收尾

- [ ] 4.1 手機實測：Claude 與一個 ACP agent 各允許、拒絕一次，另測 App 先回答、超長內容與 App 鎖定。驗證：回報每項結果；沒有實機時明確標為未驗。[after: 2.3, 3.1]（2026-12-28：真實 Claude 與 Antigravity 搭配假的 Bot API，允許、拒絕、App 先回答都通過；手機與真實 Telegram 未驗）
- [x] 4.2 功能文件中英文版、隱私文件、CHANGELOG 與 Roadmap 反映新功能與限制。驗證：隱私文件寫明送到 Telegram 的內容，Roadmap 對應項目打勾。[after: 4.1]
