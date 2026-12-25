## Why

使用者常需要把密碼、token 或提權密碼交給 AI agent 代為操作，但現在唯一的管道是貼進聊天室：密文會被存進資料庫歷史、agent 的對話紀錄檔與日誌，之後無法收回。需要一條「只在記憶體、限時、不進聊天內容」的臨時傳輸管道，讓 agent 能用密碼做事，卻看不到密碼。

## What Changes

- 新增記憶體密文庫：密文只存在 RAM，建立時必須指定存活秒數，可限定只能用一次，到期或撤銷時清零；並提供把輸出中的密文替換成 `[REDACTED]` 的遮罩功能。
- 新增 MCP 工具：`request_secret`、`run_with_secret`、`list_secrets`、`revoke_secret`、`revoke_all_secrets`。所有工具只回傳狀態與剩餘存活秒數，絕不回傳密文。
- `request_secret` 不無限阻塞：使用者尚未輸入時回報「等待中」，agent 之後輪詢同一個 `request_secret` 取得結果。
- `run_with_secret` 以不經 shell 的方式執行本機指令，密文只能經環境變數或 stdin 注入；呼叫直譯器前須經使用者在聊天畫面核准；回傳的輸出先遮罩。
- 新增兩張聊天畫面卡片：輸入密碼卡（密碼可顯示切換、存活時間選項、單次使用、逾時自動取消）與指令核准卡。密文走獨立的 WebSocket 訊息類型，不寫入 `messages`、`queued_messages` 資料表，也不寫入日誌。
- 傳輸加密：每次提示由 server 產生一次性的臨時金鑰，私鑰只留在記憶體；前端用內建的單檔 `tweetnacl` 加密後才送出，不依賴 `crypto.subtle`。HTTPS 或 `localhost` 為完整模式；純 HTTP 為降級模式，仍加密，但卡片明確標示「不防主動攻擊（公鑰與 JS 未經驗證）」，使用者確認後才能送出。
- 文件如實寫明限制：agent 與 miniapp 在同一個作業系統帳號下，這個功能只防誤洩與落盤，不防刻意繞過的 agent；`mcp_token` 是全部 agent 共用的單一 token，`from_session_id` 由 client 自報，因此密文無法強制只給某一個會話使用。

## Non-Goals

- 不做 `ssh_exec`、臨時 SSH agent、Bitwarden `bw` 串接，留待第二階段；SSH 的金鑰來源（專用金鑰加密語，或 Bitwarden 主密碼）尚未決定。
- 不做剪貼簿複製、獨立管理視窗、稽核紀錄；密文清單先用 `list_secrets` 查詢。
- 不提供任何永久保存密文的路徑，也不寫入資料庫、設定檔或作業系統憑證庫。
- 不防刻意繞過的 agent，也不宣稱降級模式能擋主動竄改。
- 不替 miniapp 內建 HTTPS；完整模式依賴使用者既有的反向代理、tunnel 或 `localhost`。

## Capabilities

### New Capabilities

- `secret-vault`: 記憶體密文庫的存活期限、單次使用、清零與輸出遮罩規則。
- `secret-prompt-transport`: 使用者輸入密文的卡片、一次性金鑰加密傳輸、完整模式與降級模式，以及密文不進資料庫與日誌的保證。
- `secret-mcp-tools`: 讓 agent 請求密文、以密文執行本機指令、查詢與撤銷密文的 MCP 工具，及其「不回傳明文」與指令核准規則。

### Modified Capabilities

（無；既有 MCP 工具的需求不變。）

## Impact

- 後端：新增 `internal/vault`；`internal/mcp` 新增工具；`internal/ws` 新增密文提示與核准的 WebSocket 訊息類型與處理；`internal/shell` 或新模組負責不經 shell 的指令執行。
- 前端：`internal/static/js` 新增兩張卡片元件，並把單檔 `tweetnacl` 放進 `internal/static/js/vendor/`（同步更新 `SOURCES.md` 與 `THIRD_PARTY_NOTICES.txt`）。
- 依賴：使用 `go.mod` 已有的 `golang.org/x/crypto`（`nacl/box`）與 `golang.org/x/sys`；不新增 Go 依賴，也不引入 npm。
- 文件：`docs/spec` 補上威脅模型與已知限制；`CHANGELOG.md` 記錄新功能。
- 資料庫結構不變（沒有新資料表或欄位），降級回舊版不受影響。
