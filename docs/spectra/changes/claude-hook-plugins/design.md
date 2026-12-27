## Context

需求來自實際使用者：送出英文 prompt 後，在輸入框上方看到文法與用字建議，原文照常送出。

Claude Code 有兩套擴充協議：

| | command hook | mod（function hook） |
|---|---|---|
| 形式 | 外部程式，JSON 從 stdin 進、stdout 出 | JS／TSX 模組，在 Claude Code 引擎內執行 |
| 依賴 | 只要能執行程式 | 引擎提供的 `$`（`$.model.complete`、`$.ui`、`$.state` 等），畫面由引擎繪製 |
| 別的程式能不能當宿主 | 能，協議就是 JSON 與結束碼 | 要重做整個引擎介面；2.1.355 的型別檔有 32,586 行（實測） |

2026-12-27 以 Claude Code 2.1.355 在 Windows 實測：

- `claude -p` 會執行 plugin 的 `UserPromptSubmit` hook。同步 hook 的 `systemMessage` 會出現在 stream-json 的 `system`／`informational` 事件。
- 設定 `async: true` 時 hook 有執行，但輸出串流裡沒有出現 `systemMessage`（各測一次）。
- hook 收到的欄位：`session_id`、`transcript_path`、`cwd`、`prompt_id`、`permission_mode`、`hook_event_name`、`prompt`。
- 以 Haiku、停用工具、不載入使用者設定跑一次英文建議，三次分別是 4.9、4.6、4.4 秒。
- POC（`poc/claude-hook-plugins`，不進版控）：同一個外掛資料夾可由獨立的 Go 宿主執行，也可由 `claude --plugin-dir` 載入。Claude 與 Codex 當主線時外掛都有結果，外掛與主線同時跑。
- POC 以五句 prompt 各跑兩次比較：Sonnet 2.1～3.7 秒，沒有錯誤的兩句共四次都正確不顯示；Haiku 2.0～6.2 秒，四次中有一次多顯示了原句。只靠指示詞要求格式時，Haiku 會把思考過程輸出給使用者。
- 執行中修改 `instruction.txt`，下一次送出就生效，不必重啟。

既有限制：

- 後端套件必須登記層號，只有 `execAllowed` 內的套件能開子進程；單檔上限 600 行、單一函式上限 150 行。`conn_steer.go` 目前 511 行。
- 前端單檔上限 850 行，`ChatView.js` 與 `useChatSocket.js` 已在例外清單，新邏輯應放在新檔案。

## Goals / Non-Goals

**Goals:**

- 只用 Claude Code 文件上已有的格式，不新增 MINIAPP 專屬欄位。
- 所有 agent 的會話行為一致。
- 外掛失敗、逾時或很慢，都不影響訊息送出。

**Non-Goals:**

- 執行 Claude Code mod（`hooks.json` 的 `modules`）。
- 面板上的互動，包括點單字查中文。command hook 只有一次輸入與一次輸出，沒有點擊事件。範例外掛改為在結果裡直接附上建議單字的中文意思，面板文字可選取，手機可用系統的查詢或翻譯。
- 在送出前攔下、改寫訊息，或把外掛輸出加進模型上下文。
- `UserPromptSubmit` 以外的事件，以及 `http`、`mcp_tool`、`prompt`、`agent` 類型的 hook。
- shell 形式的 hook（只有 `command`、沒有 `args`）。Windows 上要先找到 Git Bash，引號規則也不同，等有實際外掛需要再加。
- 外掛市集、網頁安裝、自動更新。
- 工作室與 Telegram 會話。

## Decisions

### 採用 command hook 協議而不是自訂格式或 mod

外掛資料夾含 `.claude-plugin/plugin.json`（選填）與 `hooks/hooks.json`。不採自訂 `mod.json`，因為開發者要多學一套，也不能拿到 Claude Code 用。不採 mod，理由見 Context 的比較。

目錄名稱用 `plugins/`，畫面稱「外掛」，不用「mod」，避免與 Claude Code 的 mod 混淆。

### 由 MINIAPP 自己執行外掛

不把 `--plugin-dir` 傳給 Claude CLI。交給 CLI 執行的話只有 Claude 會話能用；同步 hook 會讓每則訊息多等外掛執行的時間；改成 async 又拿不到 `systemMessage`。

代價是同一個外掛如果也安裝在 Claude Code，Claude 會話會執行兩次。文件要寫明只裝一邊。

### 訊息首次被接受後才在背景執行

觸發點是伺服器第一次接受該 `request_id` 的時候，包含一般送出、插話，以及插話改排隊。同一個 `request_id` 重送不再觸發。這樣被拒絕的訊息不會花額度，斷線重送也不會重複花。

只在擁有者的聊天連線觸發。訪客、MCP 送入、排程、額度自動繼續與工作室喚醒都不觸發。

同一條連線有新訊息被接受時，取消前一則仍在跑的外掛；連線關閉時也取消。結果只送回送出訊息的那條連線，不廣播、不儲存。

### 只支援 exec 形式並明列不支援的部分

有 `args` 的 hook 直接啟動執行檔，不經 shell，Windows 與 Unix 行為相同。`command` 與 `args` 內的 `${CLAUDE_PLUGIN_ROOT}`、`${CLAUDE_PROJECT_DIR}` 會被替換。

外掛裡 MINIAPP 不支援的部分會在設定頁逐項列出。沒有任何可執行 hook 的外掛不能啟用。

外掛回報要擋下訊息（結束碼 2 或 `decision: "block"`）時，訊息其實已經送出。面板必須說明這一點，否則使用者會以為有保護。

### 啟用狀態存在資料庫且預設關閉

`settings` 表新增鍵 `plugins`，內容為已啟用的資料夾名稱。不放進 `GeneralSettings`，因為那是整包覆寫。外掛檔案每次觸發與每次開設定頁時重新讀取，不做快取，改檔案不必重啟。

## Implementation Contract

**外掛資料夾**

- 位置：伺服器工作目錄的 `plugins/<資料夾名稱>/`。資料夾名稱符合 `^[a-z0-9][a-z0-9-]{0,63}$`，不符合的忽略。資料夾不存在等同沒有外掛。
- `hooks/hooks.json` 形狀：`{"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"python","args":["${CLAUDE_PLUGIN_ROOT}/coach.py"],"timeout":30}]}]}}`
- `matcher`、`async`、`statusMessage` 接受但不影響行為。`timeout` 單位為秒，省略為 30，上限 120。
- 不支援項目：`modules`、其他事件、非 `command` 類型、沒有 `args` 的 hook、`plugin.json` 的 `hooks` 欄位，以及使用其他 `${CLAUDE_...}` 或 `${user_config...}` 佔位符的 hook。

**執行**

- stdin：一個 UTF-8 JSON 物件，欄位為 `session_id`（MINIAPP 會話 ID）、`transcript_path`（固定空字串）、`cwd`、`permission_mode`、`hook_event_name`（固定 `UserPromptSubmit`）、`prompt`。
- 環境變數：繼承伺服器環境，加上 `CLAUDE_PLUGIN_ROOT` 與 `CLAUDE_PROJECT_DIR`。工作目錄為會話的工作目錄。
- 逾時或取消時結束整個程序樹。stdout 與 stderr 各最多保留 64 KiB。
- 多個 hook 同時執行，各自回報。

**輸出對應**

| 結果 | 行為 |
|---|---|
| 結束碼 0，JSON 有非空 `systemMessage` | 送出面板訊息，內容最多 10,000 字元 |
| 結束碼 0，沒有輸出、純文字，或 JSON 沒有 `systemMessage` | 不顯示 |
| 結束碼 2，或 `decision` 為 `block` | 顯示「外掛要求擋下這則訊息，但訊息已經送出」與原因 |
| 其他結束碼、逾時、無法啟動、無效 JSON | 不顯示，寫一筆 warn 日誌（外掛名稱、原因，不含 prompt 內容） |

**WebSocket**：`{"type":"plugin_message","request_id":"...","value":"<外掛名稱>","content":"..."}`

**HTTP**（僅擁有者）

- `GET /settings/plugins` 回 `{"dir":"<絕對路徑>","plugins":[{"name","description","enabled","runnable","unsupported":[]}]}`
- `PUT /settings/plugins/:name`，內容 `{"enabled":true}`。找不到回 404；啟用沒有可執行 hook 的外掛回 400。

**面板**：在輸入框上方，只顯示目前會話最近一則已送出訊息的結果。內容以純文字呈現並保留換行，可選取，超過高度在面板內捲動，可關閉。送出新訊息時清掉舊內容。

**範例外掛**：`coach.py` 只用 Python 標準庫。以下情況不呼叫模型：`/` 開頭、沒有至少三個英文單字、含中日韓文字。呼叫時用 `claude -p --model sonnet --tools "" --no-session-persistence --strict-mcp-config --setting-sources ""`，指示詞從 `instruction.txt` 經 `--system-prompt-file` 傳入，原句經 stdin 傳入。輸出格式的固定規則寫在 `coach.py`（以 `--append-system-prompt` 傳入）：模型把要給使用者看的文字放進 `<show></show>`，程式只取標籤內的內容。標籤內為空、沒有標籤，或內容與原句相同時不輸出。使用者改 `instruction.txt` 就能調整顯示內容與排版，不會弄壞這段規則。

**範圍內**：上述探索、開關、執行、面板、範例與文件。**範圍外**：Non-Goals 所列各項。

**驗收**：`go test ./internal/... ./cmd/...`、`node --test scripts/*.test.cjs`、`python scripts/build-css.py --check` 通過；範例外掛以 `claude plugin validate` 驗證通過；在 Claude 與另一種 agent 的會話各實際送出一句英文並看到面板。

## Risks / Trade-offs

- [外掛擁有伺服器帳號的完整權限] → 預設關閉、只有擁有者能開、不提供網頁安裝；設定頁在開關旁寫明。
- [啟用後，能寫入 `plugins/` 的 agent 可以改掉外掛內容] → 文件說明此風險；第一版不做內容雜湊鎖定，風險與 Claude Code 使用者自己的 hook 相同。
- [訊息內容可能含機密，外掛會讀到並可能送給模型供應商] → 設定頁寫明外掛看得到每則送出的訊息；日誌不記錄 prompt。
- [每則符合條件的英文訊息多一次模型呼叫] → 範例外掛先在本機過濾，預設關閉。
- [等待時間只在一台機器上測過，Sonnet 為 2.1～3.7 秒（10 次）] → 在背景執行，不影響送出；驗收時在實際環境再計時一次。
- [Claude Code 日後修改 hook 協議，官方文件沒有承諾穩定] → 只依賴少數欄位，忽略不認識的欄位。

## Migration Plan

沒有資料遷移。沒有 `plugins/` 資料夾時行為與現在相同。要停用時關掉所有外掛或移走資料夾；退回舊版程式時，`settings` 表多出的鍵會被忽略。

## Open Questions

- 點單字查中文是否要做。需要時另開提案；它不是 command hook 協議能表達的功能。
