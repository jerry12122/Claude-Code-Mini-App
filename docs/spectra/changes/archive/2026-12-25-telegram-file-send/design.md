## Context

`internal/tg` 目前只有文字通知 `Notify`。`internal/mcp` 的圖片附件已用 `canonicalRegular`（解析符號連結、只收一般檔案）加上 `pathInside`／`pathInsideUpload` 限制路徑。MCP 呼叫沒有經過驗證的呼叫者身分，`session_id` 是呼叫端自己填的。網頁登入的預設通知對象由 `internal/server/runtime_prefs.go` 提供（設定頁可改）。

## Goals / Non-Goals

**Goals**

- 手機上只要對 agent 說「把那個檔案傳給我」，檔案就出現在 Telegram。
- 路徑限制與圖片附件一致。

**Non-Goals**

- 一次傳多個檔案、資料夾打包、超過 Telegram 上限的切割。
- 傳給指定對象或群組。
- 網頁 UI 的「傳到 Telegram」按鈕。
- 依檔名或內容判斷是否為機密檔案（agent 本來就讀得到並能印出內容，這層擋不住）。
- 把任意檔案做成聊天附件。

## Decisions

### 一律用 sendDocument

保留原始位元組與檔名；sendPhoto 會重新壓縮。

### 收件人順序

1. 預設通知對象（在白名單內）。
2. 白名單只有一人時用那個人。
3. 其他情況回錯誤，請使用者在設定頁指定。

不沿用 `post_message` 通知的「發給所有白名單使用者」：檔案外送的代價比文字通知高。

### 路徑與大小

路徑必須是該會話工作目錄或其受控上傳區內的一般檔案。上限 50 MB（依 Telegram Bot API 文件的 multipart 上傳上限，已用真的 bot 傳過 52427776 bytes；剛好 52428800 bytes 只用假的傳送函式測過）。超過、空檔、不存在或在範圍外都在送出前拒絕。

### bot token 不外漏

`net/http` 的錯誤字串帶完整網址，網址含 token。回給呼叫端與寫進 log 的錯誤一律先把 token 換掉。

### 傳送紀錄

成功後在該會話寫一則 system 訊息（檔名、大小），並廣播讓畫面即時更新。不觸發 agent 執行。紀錄寫入失敗時仍回報已送達，避免呼叫端重送。

### 授權

沿用 MCP 既有的 token 驗證。Claude 在 `default` 權限下呼叫這個工具本來就要授權；kiro 唯讀模式不得開放這個工具。

## Implementation Contract

- 工具 `send_telegram_file`，輸入 `session_id`、`path`（必填）、`caption`（選填，超過 1024 字元拒絕）。
- 成功回 `ok`、檔名、位元組數、sha256。
- 失敗回中文原因：沒有設定 bot token、找不到收件人、路徑不允許、檔案過大或為空、Telegram 拒絕（收件人沒對 bot 按過開始時為 403）。
- 測試用可替換的傳送函式，不打真的 Telegram。

## Risks / Trade-offs

- `session_id` 可任意填：持有 MCP token 的呼叫端能傳任何會話工作目錄內的檔案。收件人固定是擁有者，所以外送對象不受影響。
- 工作目錄內的 `.env` 等機密檔也傳得出去，會留在 Telegram 雲端。靠授權提示與聊天紀錄讓使用者看得到。
