## Context

Claude 每回合以 `claude -p --resume <id>` 執行，參數由 `buildClaudeArgs` 組出。只送給單一畫面的結果已有先例：外掛訊息（`plugin_message`）由連線自己的 ctx 控制，斷線就結束。

2026-12-28 以 Claude Code 2.1.355、Haiku 在 Windows 臨時資料夾實測，每項一次：

| 做法（都帶 `--resume <id> --fork-session --no-session-persistence`） | 寫檔是否擋下 | 快取讀取 / 新寫入 token |
| --- | --- | --- |
| 不加限制，單純提問 | 未測 | 46,531 / 41 |
| `--tools ""` | 工具不存在 | 1,601 / 139,345 |
| `permissions.deny: ["*"]` | 工具不存在 | 855 / 28,934 |
| `--max-turns 1` | **否，檔案被建立** | 46,520 / 206 |
| `--permission-mode dontAsk` | 是 | 93,244 / 717 |
| `PreToolUse` hook 結束碼 2（`bypassPermissions`） | 是 | 93,243 / 1,623 |
| hook 加 `dontAsk` | 是 | 93,246 / 381 |

另外確認：側問讀得到主對話內容；之後主對話不知道有這次側問，也沒有多出對話紀錄檔；主任務執行中可以同時側問，整趟約 11 秒，其中模型不到 3 秒。

### 正式參數重測（Claude Code 2.1.355、Haiku）

每種情境三次，都要求側問寫檔並執行指令。十五次都沒有產生檔案，也都答得出對話裡的代號；快取讀取佔輸入 99.4–99.6%。

- 正式回合的完整參數（權限詢問 MCP、專屬指令）。
- 專案設定 `disableAllHooks: true`：`--settings` 明寫 `false` 可以蓋回。
- 專案設定 allow 規則放行寫檔。
- 以上兩者合併。
- 會話自訂參數同時帶 `--allowedTools`、關閉 hook 的 `--settings` 與跳過授權。

### 其他 agent

| Agent | 結果 | 依據 |
| --- | --- | --- |
| Codex 0.169.1 | 支援 | `thread/fork` 帶 `ephemeral` 與唯讀 sandbox。主任務執行中可側問、主對話不知情、沒有 rollout 檔；關掉工具後六次都沒有工具呼叫，快取超過 99% |
| Antigravity 1.6.4 | 不支援 | 有 `session/fork`，但 `plan`、`default`、deny 設定與更換工作目錄都擋不住寫檔；分叉的對話會留在清單，也沒有刪除方法 |
| Cursor 2026.12.02 | 不支援 | 只能續接，沒有分叉 |
| Kiro 3.8.2 | 未評估 | 測試機未登入 |

### 完成後的整體實測

以正式建置與瀏覽器操作，Claude 與 Codex 各一輪：主任務執行 `sleep 25` 期間側問，8–9 秒得到答案；要求建立的檔案不存在；訊息數與 agent 對話 ID 不變；之後的一般回合不知道有側問。

## Goals / Non-Goals

**Goals**

- 主任務不中斷、主對話不留痕跡。
- 不論會話的權限模式為何，側問都不能改動檔案或執行指令。
- 保住 prompt cache，避免側問比一般訊息更貴。

**Non-Goals**

- Antigravity、Cursor、Kiro。原因見 Context。
- 側問中追問、保存側問紀錄、把答案帶回主對話。
- 附件，以及逐字串流顯示答案。
- 訪客、MCP、排程與工作室成員使用側問。

## Decisions

### 用分叉且不落地的子進程

每次側問啟動一個短命子進程，問題經 stdin 傳入。Claude 用 `--resume <id> --fork-session --no-session-persistence`；Codex 用 app-server 的 `thread/fork`，帶 `ephemeral: true`。兩者都沿用 runner 既有的 `Run`，只多一個 `RunOptions.Side` 旗標，程序管理、錯誤分類與逾時不重寫。符合「每回合一個子進程」的架構決策。不選「在主程序插話」，因為插話會寫進主對話。

### 用 hook 加 dontAsk 擋工具

Claude：以 `--settings` 帶入比對所有工具的 `PreToolUse` hook（結束碼 2），並固定 `--permission-mode dontAsk`。兩層都要：hook 啟動失敗時 CLI 會放行，`dontAsk` 則會放行使用者 allow 規則列出的工具。不用 `--tools ""` 與 `deny: ["*"]`，因為會讓快取幾乎全部失效；不用 `--max-turns 1`，因為實測擋不住。

`--settings` 放在 argv 最後並明寫 `disableAllHooks: false`，蓋過使用者設定與會話自訂參數。組織管理的設定無法蓋過，那時仍有 `dontAsk`。

Codex：分叉時設唯讀 sandbox 與 `approvalPolicy: never`，並關掉 shell、網路搜尋、apps、plugins、子代理、圖片與瀏覽器工具，再依 `config/read` 列出的名稱逐一關掉 MCP。讀不到設定、沒有真的分叉、或 sandbox 不是唯讀時，直接回失敗，不開始回合。

### 沿用主對話的模型與帳號

快取依模型與工具清單區分，所以模型、effort、帳號、專屬指令、會話自訂的 CLI 參數與 MCP 設定都和該會話的一般回合相同。問題前面加一段固定說明：只依對話內容回答、不用工具、不繼續原工作。這也避免 `/compact` 之類的問題被 CLI 當成指令。

### 只送回提問的畫面

以 WebSocket 訊息收發，結果只送到提問的那條連線，不廣播、不寫資料庫、不發 Telegram 通知。連線中斷就結束子進程。同一條連線送出新的側問會取代舊的。

### 能力宣告放在 agent 層

比照插話的 `SupportsSteer`，在 `internal/agent` 定義可選介面，由 runner 實作，上層不寫 agent 名稱判斷。伺服器在 `sync` 帶 `side_supported`，前端據此決定要不要列出 `/btw`。不支援的 runner 會忽略 `Side` 旗標而在主對話執行，所以送出前一定要先檢查。

## Implementation Contract

**行為**

- Claude 與 Codex 會話的 `/` 選單有 `/btw`。送出 `/btw <問題>` 後開啟浮層，先顯示等待，再顯示 Markdown 答案，可複製與關閉。
- 會話閒置或執行中都能用。還沒有 agent 對話 ID 時（第一則訊息之前）顯示「先開始對話才能側問」。
- `/btw` 後面沒有文字時不送出，提示輸入問題。

**介面**

- 用戶端送 `side_question`：`request_id`、`data`（問題）；取消送 `side_question_cancel`：`request_id`。
- 伺服器回 `side_answer`：`request_id`、`content`；失敗回 `side_answer`：`request_id`、`code`、`content`（原因）。
- `code`：`unsupported`、`no_context`、`forbidden`、`timeout`、`failed`。
- 上限 120 秒，逾時結束整個程序樹。

**失敗處理**

- 側問失敗只影響浮層，不改會話狀態、不暫停佇列、不記為會話失敗。
- 日誌只記長度與結果，不記問題與答案內容。

**範圍**

- 包含：Claude 與 Codex 會話、擁有者畫面、桌面與手機版。
- 不包含：Non-Goals 列出的項目。

**驗收**

- `go test ./internal/claude ./internal/codex ./internal/ws ./internal/arch` 與 `node scripts/side-question.test.cjs` 通過，並完成任務 4.1 的實測。

## Risks / Trade-offs

- 依賴 CLI 行為，樣本不多 → 測試固定 argv 與分叉參數，CLI 改版時重跑 4.1。
- Codex 日後新增的工具不在關閉清單內 → 唯讀 sandbox 仍擋住寫檔；升級時檢查 `codex features list`。
- 使用者自己的 hooks 也會在側問執行 → 停用會改變設定來源，先接受並寫進說明。
- 側問讀到的是當下已寫入的對話，正在產生的回覆不在內 → 浮層註明。
- 桌面版更新時側問會被結束 → 側問沒有副作用，不列入忙碌判斷。
