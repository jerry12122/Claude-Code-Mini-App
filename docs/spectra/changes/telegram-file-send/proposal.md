## Why

使用者常用手機操作。agent 產出的檔案留在伺服器上：`post_message` 只能附圖片，Telegram 內建 WebView 的附件下載也不可靠。需要讓 agent 直接把檔案傳到使用者的 Telegram 聊天室。

## What Changes

- 新增 MCP 工具 `send_telegram_file`：把會話工作目錄或受控上傳區內的一個檔案，以 Telegram bot 的文件訊息傳給擁有者，可附說明文字。
- 收件人由伺服器決定（預設通知對象，否則白名單唯一使用者），呼叫端不能指定。
- 傳送結果寫回該會話的聊天紀錄，使用者看得到什麼檔案離開了伺服器。
- 傳送失敗的錯誤訊息不含 bot token。

## Capabilities

### New Capabilities

- `telegram-file-send`: agent 經 MCP 把伺服器上的檔案傳到擁有者的 Telegram。

### Modified Capabilities

（無）

## Impact

- Affected specs: telegram-file-send
- Affected code:
  - New: internal/tg/document.go, internal/mcp/telegram_file.go 與各自的測試
  - Modified: internal/mcp/tools.go（工具註冊）, internal/mcp/server.go, internal/server/routes.go（注入預設通知對象）, CHANGELOG.md
- 外部服務：檔案內容會送到 Telegram 的伺服器。
- 不新增第三方套件（標準函式庫 multipart）。
