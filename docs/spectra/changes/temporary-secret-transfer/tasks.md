## 1. 密文庫

- [x] 1.1 依「密文庫放 L1 `internal/vault`」新增套件並在 `internal/arch/arch_test.go` 的 `layerOf` 登記為 L1：實作 Secrets exist only in memory（僅記憶體，無任何落盤路徑）、Lifetime is mandatory（缺少、0、負數或非整數的 `ttl_seconds` 被拒絕）、Expired secrets are wiped and unusable（背景清理在到期時清零，過期後即使清理未跑也讀不到）、Single-use secrets（`max_uses` 為 1 用完即清）、Revocation wipes immediately（單筆與全部撤銷，回報筆數）。驗證：`go test ./internal/vault/` 涵蓋 spec 中的 lifetime 表格範例、到期、單次使用、重設存活時間與撤銷全部；`go test ./internal/arch/` 通過。
- [x] 1.2 [after: 1.1] 實作 Metadata never contains the value 與 Output redaction：清單與狀態只含 id、描述、`ttl_seconds`、剩餘秒數、使用次數、`max_uses`，不含值、雜湊、前綴或長度；`Redact` 由長到短取代為 `[REDACTED]`。依「輸出先遮罩再截斷」另提供遮罩後再截斷、且結尾不留任何密文前綴的函式。驗證：`go test ./internal/vault/` 含 `pass`／`password123` 重疊範例、無密文原樣回傳、截斷在 `hunt` 處結尾被捨棄、清單輸出不含值。
- [x] 1.3 [after: 1.1] 依「記憶體保護盡力而為」在 Windows 用 `VirtualLock` 與 `CryptProtectMemory`、其他平台用 `mlock`，實作 Memory protection is best effort：保護呼叫失敗時仍可儲存、使用與清零。驗證：`go test ./internal/vault/` 以可注入的失敗保護函式覆蓋「保護失敗仍可用且仍會清零」；在 Windows 上 `go vet ./internal/vault/` 與 `GOOS=linux go vet ./internal/vault/` 都通過。

## 2. 不經 shell 的執行

- [x] 2.1 依「不經 shell 的指令執行放進 `internal/shell`」新增直接執行函式：以可執行檔與引數陣列啟動（不經 `cmd /C`、`sh -c`），密文只經指定環境變數或 stdin 進入，`args` 內的 `; rm -rf ~` 作為單一字面引數；支援工作目錄、逾時（逾時用 `proc` 的 `KillTree` 終止整棵行程樹）與每條輸出串流的上限。驗證：`go test ./internal/shell/` 涵蓋環境變數注入、stdin 注入加換行、字面引數、逾時後子行程被清除、輸出超過上限時標記截斷、可執行檔不存在回傳不含環境變數的錯誤。

## 3. 提示、加密與核准（ws）

- [x] 3.1 [after: 1.2] 依「提示與核准的狀態放 `ws`（L4），記憶體 only」與「傳輸加密用 NaCl box（X25519）＋ vendor 的 tweetnacl」新增提示註冊表：每個提示產生新的 X25519 金鑰、私鑰只在記憶體，實作 One-time key encryption（只收一次提交、成功／取消／逾時後丟棄私鑰、解密失敗保持待處理、未知或逾時提示一律拒絕）與 Prompt lifetime and reconnection 的狀態機（`pending`／`stored`／`cancelled`／`expired`，終態只回報一次，同一 `secret_id` 同時最多一個待處理提示，提示逾時 180 秒）。驗證：`go test ./internal/ws/ -run Secret` 以 `nacl/box` 模擬前端做往返、竄改密文、重複提交、逾時、過期提示提交、取消後再提示。
- [x] 3.2 [after: 3.1] 依「密文走專用 WebSocket 訊息，並只送給擁有者連線」新增 `secret_prompt`、`secret_prompt_done`、`secret_submit`、`secret_cancel` 訊息並接上註冊表，實作 Owner-only prompts（訪客、唯讀、`mcpAgent`、`roomWake` 連線收不到提示也不能提交）與 Secret never enters history, queue, or logs（不寫入 `messages`／`queued_messages`、日誌不含密文或密文傳輸內容、不經一般聊天輸入路徑）；連線重連或載入 session 時，把仍待處理的提示放進同步資料。驗證：`go test ./internal/ws/ -run Secret` 涵蓋訪客連線收不到且提交被拒、提交前後兩個資料表筆數不變、收集日誌不含測試密文、重連後重新收到待處理提示。
- [x] 3.3 [after: 3.2] 依「直譯器核准以『指令摘要』綁定且一次性」新增核准註冊表與 `command_approval`、`command_approval_done`、`command_approval_decision` 訊息，實作 Command approval card 的後端：核准只對卡片顯示的那個指令有效、執行一次後即用盡、逾時 60 秒視為拒絕、已核准未使用最長保留 10 分鐘。驗證：`go test ./internal/ws/ -run Approval` 涵蓋核准後執行一次、第二次需新核准、引數改變不能沿用、逾時視為拒絕。

## 4. MCP 工具

- [x] 4.1 [after: 3.2] 依「工具非阻塞，狀態輪詢」新增 `request_secret`，實作 Request a secret without blocking（已有有效密文回 `stored` 不建提示、首次建立提示回 `pending` 與 `prompt_id`、輪詢不重複建卡、終態只回報一次、不存在的 `session_id` 回錯誤）；並新增 `list_secrets`、`revoke_secret`、`revoke_all_secrets`，實作 List and revoke tools（未知 id 回找不到、全部撤銷回報筆數）。驗證：`go test ./internal/mcp/ -run Secret` 涵蓋 spec 中每個 scenario。
- [x] 4.2 [after: 2.1, 3.3, 4.1] 新增 `run_with_secret`，實作 Run a local command with a secret（`env_var` 與 `stdin` 恰選其一、密文不出現在命令列、工作目錄預設為該 session 的目錄、`secret_required` 狀態）、Output is redacted（遮罩注入的密文與密文庫內所有其他密文，再截斷）、Interpreters need user approval（固定直譯器集合、`approval_pending` 與 `approval_id`、帶相同指令與 `approval_id` 重呼叫才執行、`denied`）與 Execution limits（預設 60 秒、上限 600 秒、逾時回 `timed_out`、啟動行程即算一次使用）。驗證：`go test ./internal/mcp/ -run Secret` 以 `echo` 類指令涵蓋 spec 中所有 scenario，含非直譯器不需核准、無效注入模式、`; rm -rf ~` 字面引數、印出密文被遮罩。
- [x] 4.3 [after: 4.2] 實作 No tool result contains a secret value 與 Secrets are server-wide, not per session：所有工具的結果、錯誤、日誌都不含密文；其他 session 以相同 `secret_id` 可使用密文。驗證：`go test ./internal/mcp/ -run Secret` 涵蓋行程啟動失敗、參數錯誤、密文過期時的錯誤文字都不含密文，以及 session B 使用 session A 請求的密文成功。

## 5. 前端

- [x] 5.1 依「傳輸加密用 NaCl box（X25519）＋ vendor 的 tweetnacl」把單檔 `tweetnacl` 放進 `internal/static/js/vendor/`，並更新 `SOURCES.md` 與 `THIRD_PARTY_NOTICES.txt`；新增前端加密輔助：依 `window.isSecureContext` 判斷模式（見「完整模式與降級模式由前端判斷」）並用 `nacl.box` 產生 `{client_public_key, nonce, ciphertext}`，不使用 `crypto.subtle`。同時產生固定金鑰的加密 fixture 供 Go 測試。驗證：新增的 `node scripts/secret-crypto.test.cjs` 涵蓋模式判斷與加密往返；Go 測試 `go test ./internal/ws/ -run SecretFixture` 能解開該 fixture。
- [x] 5.2 [after: 3.3, 5.1] 新增輸入密碼卡與指令核准卡，實作 Secret input card 與 Command approval card 的畫面，以及 Full mode and degraded mode：卡片顯示描述、請求者 session、密碼顯示切換、存活時間選項、單次使用、取消；降級模式顯示「不防主動攻擊」警告並在使用者確認前停用送出；核准卡顯示完整可執行檔與引數、注入方式、核准與拒絕。依 `docs/spec/frontend-architecture.md` 登記新檔，重新產生 `tailwind.css`。驗證：`node scripts/frontend-layering.test.cjs` 與 `python scripts/build-css.py --check` 通過。
- [x] 5.3 [after: 5.2] 在聊天連線 hook 接上四種新訊息並顯示卡片，載入 session 時顯示仍待處理的提示。驗證：新增的瀏覽器測試（假 WebSocket）涵蓋完整模式（localhost）與降級模式（非安全環境，未確認時送出被停用）、送出的 WebSocket 訊息內容不含輸入的明文、取消後卡片關閉。

## 6. 整合與文件

- [x] 6.1 [after: 4.3, 5.3] 新增端對端 Go 測試：從 MCP `request_secret` 開始，經加密提交、`run_with_secret` 執行，到輸出遮罩，全程確認 `messages`／`queued_messages` 筆數不變、日誌不含密文、`list_secrets` 與所有工具回傳不含密文。驗證：`go test ./internal/... -run SecretE2E`。
- [x] 6.2 [after: 6.1] 新增 `docs/spec/secret-transfer.md`，記載威脅模型與已知限制（同一作業系統帳號、`mcp_token` 共用與 `from_session_id` 自報而不隔離、降級模式不防主動攻擊、環境變數副本、編碼輸出繞過遮罩、非直譯器指令可把密文送往任意位置）；在 `docs/spec/backend-architecture.md` 的層級表加入 `vault`；更新 `CHANGELOG.md` 的 Unreleased。驗證：內容審查確認每項限制都有一句具體說明；`go test ./internal/arch/` 通過。
- [x] 6.3 [after: 6.2] 全面驗證。驗證：`go test ./internal/...` 全過、`node scripts/frontend-layering.test.cjs` 與 `python scripts/build-css.py --check` 通過、既有佇列瀏覽器測試（`scripts/queue-delivery-ui.test.py`、`scripts/queue-ui-focused.test.py`）仍通過。
