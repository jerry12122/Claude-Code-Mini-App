## Context

使用者要把密碼、token、提權密碼交給 agent 使用，但現在只能貼進聊天，密文會留在資料庫歷史、agent 自己的對話紀錄與日誌。本變更新增一條「記憶體、限時、不進聊天內容」的傳輸管道（proposal 的第一階段；SSH 相關留到第二階段）。

目前相關的既有結構：

- `internal/mcp`（L5）已直接呼叫 `internal/ws` 的匯出函式（例如建立會話、廣播訊息），工具掛在需要 `mcp_token` 的 `/mcp`；`mcp_token` 是全部 agent 共用的一把，`from_session_id` 是 client 自報。
- `internal/ws`（L4）的 `broadcaster` 會把訊息送給某 session 的所有訂閱連線，包含分享連結的訪客；訪客與唯讀連線在 `wsConn.send` 有過濾，且已有 `canUseCodexQuestions` 這種「只限擁有者連線」的判斷可類比。
- 規範：`docs/spec/backend-architecture.md` 要求新套件在 `internal/arch/arch_test.go` 的 `layerOf` 登記層號，依賴只能指向更低的層；只有 `execAllowed` 清單內的套件（含 `shell`、`proc`）能呼叫 `exec.Command`；不新增 Go 依賴。
- 前端沒有 npm，`internal/static/js/vendor/` 放單檔第三方檔案並在 `SOURCES.md` 登記；新增前端檔案要依 `docs/spec/frontend-architecture.md` 登記。
- `go.mod` 已有 `golang.org/x/crypto`（含 `nacl/box`）與 `golang.org/x/sys`。

## Goals / Non-Goals

**Goals:**

- 密文只經「使用者輸入 → 加密 → server 記憶體 → 本機指令的環境變數或 stdin」這條路，不進 `messages`／`queued_messages`、日誌、WebSocket 廣播與任何工具回傳。
- agent 全程只看到狀態與遮罩後的輸出。
- 純 HTTP 也能加密，但明確降級並要求使用者確認。

**Non-Goals:**

- 不做 `ssh_exec`、臨時 SSH agent、Bitwarden `bw` 串接、剪貼簿、管理視窗、稽核紀錄（第二階段）。
- 不防刻意繞過的 agent（它與 miniapp 同一作業系統帳號）；不防降級模式下的主動攻擊。
- 不在 miniapp 內建 HTTPS。
- 不做密文與單一 session 的強制綁定：`mcp_token` 共用、`from_session_id` 自報，做不到可信的綁定。

## Decisions

### 密文庫放 L1 `internal/vault`

密文庫是無狀態於 session 的領域工具（不持有 DB、不知道 session），符合 L1。放 L1 讓 `ws`（L4）與 `mcp`（L5）都能使用，且不用動既有層級。新套件需在 `arch_test.go` 的 `layerOf` 登記為 L1。

- 替代方案：放進 `ws`。否決，`mcp` 與 `ws` 都要用，而 `ws` 內的實作會讓 vault 難以單獨測試。

### 提示與核准的狀態放 `ws`（L4），記憶體 only

提示（prompt）需要 session 的 WebSocket 廣播與擁有者連線判斷，所以放 `internal/ws`。新增獨立檔案處理：提示註冊表（以 `secret_id` 為鍵，一個 `secret_id` 同時最多一個待處理提示）、「終態只回報一次」的結果暫存、核准註冊表。`mcp` 透過 `ws` 匯出的函式呼叫，沿用現有 `mcp → ws` 的方向。

- 替代方案：像 `PermAsker` 那樣由 `server` 注入函式。否決：`mcp` 本來就直接 import `ws`，多一層注入沒有收益。

### 工具非阻塞，狀態輪詢

`request_secret` 不等使用者；回傳 `pending`（附 `prompt_id`）後由 agent 再次呼叫同一個工具輪詢。理由：使用者可能不在手機旁，MCP 呼叫不能無限等；專案已知 `ask_session` 有 300 秒的等待上限。輪詢不重複建立卡片。終態（`cancelled`／`expired`）只回報一次，下一次呼叫才建立新提示，讓 agent 知道被拒絕而不是無限重問。

- 替代方案：阻塞等待到使用者回應（像 PassTool）。否決，理由同上。

### 傳輸加密用 NaCl box（X25519）＋ vendor 的 tweetnacl

每個提示由 server 產生一組新的 X25519 金鑰（`golang.org/x/crypto/nacl/box`），私鑰只在記憶體，提交成功、取消或逾時就丟棄。前端把單檔 `tweetnacl` 放進 `internal/static/js/vendor/`，產生一次性的臨時金鑰對，用 `nacl.box` 加密後送出 `{prompt_id, client_public_key, nonce, ciphertext}`。選 NaCl box 的理由：不依賴 `crypto.subtle`（純 HTTP 也能用），Go 與 tweetnacl 互通，且 `crypto.getRandomValues` 在非安全環境也可用。每個提示一把新金鑰，所以密文無法重放到別的提示。

- 替代方案：`crypto.subtle` 的 RSA-OAEP／ECDH。否決，純 HTTP 不可用，無法做降級模式。
- 替代方案：libsodium.js。否決，檔案大且需要 wasm，不符合單檔 vendor 的慣例。

### 完整模式與降級模式由前端判斷

前端以 `window.isSecureContext` 決定模式：安全環境顯示完整模式；非安全環境顯示降級模式，卡片說明「不防主動攻擊：公鑰與頁面 JS 都未經驗證」，並在使用者勾選確認前停用送出。兩種模式的加密流程相同，server 不需要分辨。降級模式只擋被動偷看，不擋主動竄改，文字如實寫明。

### 密文走專用 WebSocket 訊息，並只送給擁有者連線

新增 server→client 訊息（提示與狀態）與 client→server 訊息（提交、取消、核准決定）。`wsConn.send` 對訪客、唯讀、`mcpAgent`、`roomWake` 連線丟棄這些訊息；處理端同樣只接受擁有者連線的提交。這些訊息不經 `clientMsg` 的聊天輸入路徑，不寫入 `messages`／`queued_messages`，日誌只記錄類型與 prompt id，不記錄內容或密文。連線重新建立或載入 session 時，把該 session 仍在等待的提示放進同步資料，所以不會漏掉卡片。

### 不經 shell 的指令執行放進 `internal/shell`

`run_with_secret` 需要 `exec.Command`，而規範只允許 `execAllowed` 內的套件。`shell`（L1）已在清單內，新增一個直接執行的函式（不經 `cmd /C` 或 `sh -c`），收可執行檔、引數陣列、環境變數、stdin、工作目錄與逾時；逾時時用 `proc` 的 `KillTree` 終止整棵行程樹；擷取輸出時設上限。`mcp` 只負責組裝呼叫與遮罩。

### 輸出先遮罩再截斷

先對完整擷取的輸出做遮罩，再截斷；截斷後若結尾剛好是任何密文的前綴，就把那段一併捨棄，避免洩出部分密文。遮罩對象是注入的密文與目前密文庫中所有其他密文。

### 直譯器核准以「指令摘要」綁定且一次性

固定的直譯器與 shell 集合（`python`、`python3`、`py`、`node`、`deno`、`bun`、`ruby`、`perl`、`php`、`lua`、`powershell`、`pwsh`、`cmd`、`bash`、`sh`、`zsh`、`fish`、`dash`、`ksh`、`wsl`，比對時忽略大小寫與 `.exe`）需要使用者核准。核准以 `secret_id`、可執行檔、引數、注入方式、工作目錄的摘要為鍵，核准後只能執行一次；引數變了就不能沿用。第一次呼叫回 `approval_pending`，核准後 agent 帶 `approval_id` 重呼叫同一個指令。

### 記憶體保護盡力而為

Windows 用 `VirtualLock` 與 `CryptProtectMemory`（`SAME_PROCESS`）；其他平台用 `mlock`（盡力）。任何保護呼叫失敗都不阻擋儲存，只退回可清零的 `[]byte`。密文一律用 `[]byte` 處理並在使用後清零；但環境變數注入必須轉成字串交給 `exec.Cmd`，那份副本要等垃圾回收才消失，文件如實記載。

## Implementation Contract

**行為**

- agent 呼叫 `request_secret`，使用者在指定 session 的聊天看到輸入卡，輸入並選擇存活時間後，密文以加密形式送到 server 並存入密文庫；agent 輪詢看到 `stored`。
- agent 呼叫 `run_with_secret`，指令在本機執行，密文只經環境變數或 stdin 進入；回傳的輸出已遮罩。
- 任何工具、日誌、資料表、廣播中都不會出現密文或其密文傳輸內容。

**介面與資料形狀**

MCP 工具（回傳皆為 JSON，從不含密文）：

- `request_secret`：入 `{session_id, secret_id, description?, default_ttl_seconds?}`；出 `{status: "stored"|"pending"|"cancelled"|"expired", secret_id, prompt_id?, remaining_seconds?}`。
- `run_with_secret`：入 `{session_id, secret_id, executable, args[], env_var? | stdin?, workdir?, timeout_seconds?, approval_id?}`；出 `{status: "completed"|"timed_out"|"approval_pending"|"denied"|"secret_required", exit_code?, stdout?, stderr?, truncated?, approval_id?}`。
- `list_secrets`：出每筆 `{secret_id, description, ttl_seconds, remaining_seconds, use_count, max_uses}`。
- `revoke_secret`：入 `{secret_id}`；`revoke_all_secrets`：出 `{revoked: <count>}`。

WebSocket 訊息（名稱供實作時定案，語意固定）：

- server→client：`secret_prompt`（`prompt_id`、`secret_id`、`description`、`requester_session_id`、`server_public_key`、`default_ttl_seconds`、`expires_at`）、`secret_prompt_done`（`prompt_id`、終態）、`command_approval`（`approval_id`、完整可執行檔與引數、注入方式、工作目錄、`expires_at`）、`command_approval_done`。
- client→server：`secret_submit`（`prompt_id`、`client_public_key`、`nonce`、`ciphertext`、`ttl_seconds`、`single_use`）、`secret_cancel`（`prompt_id`）、`command_approval_decision`（`approval_id`、`allow`）。

設計取值（未經量測，實作時可調整，改動需同步 spec）：提示逾時 180 秒；核准逾時 180 秒、已核准未使用的核准最長保留 10 分鐘；存活時間上限 24 小時；單一密文長度上限 16 KiB；`run_with_secret` 預設逾時 60 秒、上限 600 秒；每條輸出串流上限 64 KiB。

**失敗模式**

- 密文解密失敗、提示不存在、已逾時、已提交：拒絕且不改變狀態，提示維持原狀（解密失敗時）。
- `session_id` 不存在：工具回錯誤，不建立提示。
- 注入模式不是恰好一種、工作目錄不存在、可執行檔找不到：工具回錯誤，訊息不含密文與環境變數。
- 保護記憶體的系統呼叫失敗：靜默退回，不影響功能。

**驗收**

- `go test ./internal/vault/ ./internal/shell/ ./internal/ws/ ./internal/mcp/` 涵蓋：存活期限與清零、單次使用、遮罩（含重疊密文與截斷）、`nacl/box` 往返與竄改與重放、訪客收不到提示、資料表筆數不變、日誌不含密文。
- 跨語言檢查：前端以固定金鑰產生的加密 fixture，Go 測試能解開。
- `go test ./internal/arch/` 通過（新套件已登記為 L1）、`go test ./internal/...` 全過。
- 前端：單元測試（模式判斷、加密）與瀏覽器測試（完整與降級兩種模式的卡片、送出的請求不含明文）通過；`python scripts/build-css.py --check` 與 `node scripts/frontend-layering.test.cjs` 通過。

**範圍邊界**

- 範圍內：`internal/vault`、`internal/shell` 的直接執行函式、`internal/ws` 的提示與核准、`internal/mcp` 的五個工具、兩張卡片與 vendor 的加密檔、`docs/spec` 的威脅模型與限制、`CHANGELOG.md`。
- 範圍外：SSH、剪貼簿、管理視窗、稽核紀錄、多 session 強制隔離、HTTPS 終止、資料庫結構變更。

## Risks / Trade-offs

- [agent 與 miniapp 同一作業系統帳號，可讀記憶體或直接執行指令] → 文件明寫只防誤洩與落盤；不宣稱防惡意 agent。
- [agent 被提示注入後，用 `run_with_secret` 把密文送到任意位置，例如 `curl` 打到外部網址；非直譯器指令不需核准] → 核准卡片對直譯器強制；是否預設所有指令都要核准，列為待決定（見下）。
- [輸出經編碼（例如 Base64）後印出會繞過字面遮罩] → 直譯器核准降低風險，文件列為已知邊界。
- [純 HTTP 降級模式擋不了主動竄改] → 卡片明確警告並要求確認；完整模式依賴 HTTPS 或 localhost。
- [`mcp_token` 共用，任何持有者可用任何 `secret_id`] → 卡片顯示請求者 session 供使用者辨識；文件與 spec 明寫不隔離。
- [環境變數注入會留下字串副本直到垃圾回收] → 文件記載；stdin 注入沒有這個副本問題時優先建議。
- [提示只存在記憶體，server 重啟會遺失卡片與密文] → 屬預期行為；agent 重新呼叫即可。
- [新增的 WebSocket 訊息若被誤納入既有的廣播與日誌路徑會洩密] → 專用訊息類型加過濾，並有「日誌與資料表不含密文」的測試擋住。

## Migration Plan

- 不改資料庫結構；功能只有在 `mcp_token` 已設定、agent 呼叫新工具時才啟動，不影響既有行為。
- 回退：還原程式即可；記憶體中的密文隨行程結束消失。

## Open Questions

- **是否預設所有 `run_with_secret` 都需核准？** 預設只核准直譯器，便利但把密文送到任意位置的風險交給使用者平常的警覺；全部核准更安全但每次都要點一下。需要使用者決定，或在輸入卡加「每次執行都核准」選項。
- 提示掛在沒有任何畫面開著的 session 時，使用者不會知道有卡片在等；是否要接現有的通知（例如 Telegram）留待後續。
