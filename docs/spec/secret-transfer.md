# 臨時密文傳輸 (Secret Transfer)

使用者要把密碼、token、提權密碼交給 agent 使用，又不想讓它進聊天紀錄時用。
行為規格在 `docs/spectra/changes/temporary-secret-transfer/`（歸檔後在 `docs/spectra/specs/`）；本文記錄**威脅模型與已知限制**。

## 資料流

```
使用者輸入 → 前端 NaCl box 加密（一次性金鑰） → WebSocket secret_submit
  → ws 解密 → vault（僅記憶體、限時、可只用一次）
  → run_with_secret：internal/shell 直接啟動指令（不經 shell），密文只經環境變數或 stdin
  → 輸出先遮罩再回給 agent
```

* `request_secret` 非阻塞：回 `pending` 後由 agent 輪詢；`cancelled`／`expired` 只回報一次。
* 每個提示一組新的 X25519 金鑰，私鑰只在記憶體，提交成功、取消或逾時就清零。
* 提示、核准與提交使用專用的 WebSocket 訊息，`wsConn.send` 只送給擁有者連線（訪客、唯讀、`mcpAgent`、`roomWake` 一律收不到）。
* 不寫 `messages`／`queued_messages`；日誌只記訊息類型與 prompt id。
* 每個指令用到密文前都要先過關，順序是：已核准過的用途 → 獨立審查 → 使用者在核准卡確認。
* 獨立審查（`internal/mcp/secret_review.go`，由設定「危險指令先自動審查」開關）：另一個不帶工具的 AI 讀完整指令、最近的對話和指令提到的原始碼檔案，不會拿到密文。腳本改過就重新審查；引用了沒附上的檔案、執行檔不在 PATH 的資料夾裡、審查失敗、或使用者拒絕過，都改成問使用者。給審查看的對話不含系統通知：裡面的「使用者已核准」會被當成有人假冒核准。
* 核准卡先顯示審查的說明，完整指令收在「看完整內容」裡（沒有審查說明時用 agent 寫的一句，指令直接攤開），以及兩種核准：
  * **核准一次**：綁定指令摘要，用完即失效，引數一改就要重新核准。
  * **之後不再問**：綁定用途。同一個 session、同一份密文、同一種注入方式與工作目錄、同一用途直接放行，到密文過期、撤銷或換新值為止。只能用一次的密文不提供這個選項。
* 用途怎麼算（`internal/mcp/secret_scope.go`）：
  * 直譯器執行腳本檔（`python a.py`）：綁定檔案內容，參數可以不同。
  * 其他直譯器用法（`python -c`、`powershell`、`cmd`）與 `env`、`sudo` 這類 launcher：等於能執行任何內容，卡片會明講。
  * `curl`、`ssh` 等連網工具：綁定主機與選項，只放寬網址路徑與 JSON 內容。`curl -K` 的網址藏在設定檔裡，只能逐次核准。
  * 其他執行檔：任何參數；參數裡有網址時限定主機。執行檔以路徑指定時，內容也算進用途。
* 純 HTTP（`window.isSecureContext` 為 false）走降級模式：同樣加密，但卡片顯示警告，未勾選確認前不能送出。

## 威脅模型：防什麼

* 密文進入聊天歷史、資料庫、佇列、日誌，或被 agent 的對話紀錄與工具回傳記下來。
* 同網路的被動偷看（降級模式也擋）。
* 密文落盤：只存記憶體；盡力防換出（Windows `VirtualLock`／`CryptProtectMemory`，其他平台 `mlock`），保護失敗時退回可清零的位元組陣列。

## 已知限制（不要高估這個功能）

1. **與 agent 同一個作業系統帳號**：能讀 miniapp 行程記憶體或直接執行指令的惡意 agent 拿得到密文。這個功能防的是誤洩與落盤，不防刻意繞過。
2. **不隔離 session**：`mcp_token` 是全部 agent 共用的一把，`from_session_id` 由 client 自報，所以任何持有者可用任何 `secret_id`；卡片上的請求者 session 只供辨識。
3. **降級模式不防主動攻擊**：公鑰與頁面 JS 都沒經過驗證，能竄改 HTTP 頁面的人可以換掉公鑰或腳本。要完整模式請用 HTTPS 或 localhost。
4. **環境變數注入會留字串副本**：`exec.Cmd` 需要字串，那份副本要等垃圾回收才消失。能用 stdin 時優先用 stdin。
5. **編碼後的輸出只部分遮罩**：除了字面值，也遮 Base64（三種位元組對齊）、URL-safe Base64、hex 與百分比編碼（長度 8 以上的形式）。其他轉換（加密、反轉、切段、自訂編碼）不會被遮；核准卡是這一項的主要防線。
6. **審查可能看錯**：它是另一個 AI，看的是程式碼內容，不會執行。刻意寫得很隱晦的腳本有機會騙過它；要每次自己看，就關掉「危險指令先自動審查」。
7. **用途看不到間接的改動**：腳本匯入的其他檔案、`~/.curlrc`、`~/.ssh/config` 被改掉時不會重新詢問；核准過的主機若轉址，指令也會跟著走。不放心就選「核准一次」。
8. **記憶體鎖頁不是引用計數**：密文與提示私鑰用 `VirtualLock`／`mlock` 盡力防換出，但小緩衝區可能共用同一頁，釋放其中一個會連帶解開鄰居的鎖。只是少一層保護，不影響功能。
9. **伺服器重啟即遺失**：提示與密文只在記憶體，重啟後 agent 需要重新請求。
10. **沒有稽核紀錄**：這是刻意的「無紀錄保留」；除了伺服器記錄檔裡審查結論那一行，事後查不到誰用過哪份密文。

## 設計取值（未經量測，可調整，需同步 spec）

輸入卡預設勾選「只用一次」；同時待處理的提示與核准各最多 8 個；提示逾時 180 秒；核准逾時 180 秒、已核准未使用最長保留 10 分鐘；存活時間上限 24 小時；單一密文 16 KiB；`run_with_secret` 預設逾時 60 秒、上限 600 秒；每條輸出串流上限 64 KiB。

使用者在輸入卡按送出／取消，或在核准卡按核准／拒絕後，若該 session 的 agent 這一輪已結束，伺服器會代送一則「[系統通知]」使用者訊息喚醒它（含 secret_id 或 approval_id，不含密文）；agent 還在跑時延後到這一輪結束再送（你中斷該輪則不送）。逾時不喚醒。

## 驗證

`go test ./internal/vault/ ./internal/shell/ ./internal/ws/ ./internal/mcp/ -run "Secret|Approval|RunDirect"`、`node scripts/secret-crypto.test.cjs`、`python scripts/secret-ui.test.py`（需要 Playwright 與 Edge）。
