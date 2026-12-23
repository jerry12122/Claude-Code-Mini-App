# agy 預設改走 ACP：需求、現況與做法

狀態：規劃中。main 上已有 ACP 程式，但只有帶專屬指令的會話才走。

> **這份文件夠開工。** 目標在第 1 節，現況在第 2 節，建議做法在第 3 節，驗收在第 4 節。
> 細節由實作者自己判斷（第 5 節）。使用者另有 `agy-acp-spec.md`，目前不在 repo 裡（2026-12-23 查過）；手上有的話以它為準，和這份有出入時先問使用者。
> 這是任務模式（`docs/plan/todo/task-mode.md`）的一部分，但程式和任務模式不重疊，可以和任務模式的 PR 平行做。

## 1. 使用者的需求（2026-12-23）

使用者原話：「agy 全面改走 ACP」、「Kiro 先不動」。原本說「整件事由你做」（指 Claude），同一天後來改成「miniapp 開發我都交給 grok」，所以這件也交給實作者。

還沒定，規格先寫的暫定預設（使用者原話：「還沒定，先不要當成定案」）：

- **agy 的權限預設：** 每次都問；30 分鐘沒人批准就拒絕那一步。
- **舊 stream-json 什麼時候刪：** 先再留兩個版本。

這兩項照暫定預設做，不用停下來等。PR 說明要標明這兩項是暫定，數值和開關集中在一處，之後好改。

## 2. main 上目前有的（2026-12-23，main = `8e6acce`，版本 0.31.0）

### 走哪一條（`internal/antigravity/runner.go` 的 `Runner.Run`）

- `opts.SystemInstruction` 不是空的 → `runACP`（`agy acp`）。
- 否則設了 `CC_AGY_FORCE_PRINT_TEXT=1` → `runPrintText`（`agy --print`）。
- 否則 → `runStreamJSON`（`agy --output-format stream-json`）。**這是目前的預設**，大部分 agy 會話走這條。
- 專屬指令來自會話自己的設定，或全域指示設為原生模式時（`internal/ws/instruction.go` 的 `nativeSystemInstruction`）。
- 文件 `docs/spec/antigravity-cli.md` 第 18、113–125 行寫的就是這個選路。

### ACP 已經做好的（`acp.go`、`acp_runner.go`、`acp_session.go`）

- `initialize` 要求 `_meta.antigravity.systemPrompt.append`，續接要 `loadSession`；`session/new`／`session/load` 帶 `cwd` 與指令。
- 權限模式：`default`／`acceptEdits`／`plan` 用 `session/set_mode`；`bypassPermissions`／`yolo` 在啟動時加 `--dangerously-skip-permissions`。
- 模型用 config option 或 `session/set_model`，effort 對應 `thought_level`。
- 文字、思考、工具事件轉成共用的 runner 事件；取消先送 `session/cancel`。
- 2026-11-12 用 agy 1.5.6 實測過 new 與跨程序 load（見 `docs/spec/antigravity-cli.md` 第 125 行）。

### 授權（第 1 節「每次都問」要用的）

- `internal/ws/conn_agent.go` 約第 110 行：只有 `TypeKiroACP`，或 `TypeAntigravity` **且有專屬指令**時，才把 `opts.RequestPermission` 接到 `h.requestACPPermission`。沒專屬指令的 agy 會話不會跳授權面板。
- `requestACPPermission`（`internal/ws/conn_agent_perm.go`）走 `askUser`：廣播 `permission_request`、Telegram 通知、等使用者按允許或拒絕，再依 `kind` 對到 `allow_once`／`reject_once` 的 optionId。
- **30 分鐘：** ACP 的請求處理在 `acp.go` 的 `requestWorker`，每個請求的 ctx 是 `acpPromptTimeout`（30 分鐘，`acp_session.go` 第 15 行）。逾時後 `acpRunState.permission`（`acp_runner.go`）因為 `ctx.Err() != nil` 回 `{"outcome":"cancelled"}`，**不是選拒絕的選項**。依 ACP，`cancelled` 是給整輪被取消用的，所以現在逾時的效果不是「拒絕那一步」。
- **另一個 30 分鐘：** `session/prompt` 本身的上限也是 `acpPromptTimeout`（`acp_session.go` 約第 221 行）。等授權等了快 30 分鐘時，整輪 prompt 也會一起逾時。

### stream-json 有、ACP 沒對到的

- **原生 `/compact`：** `runner.go` 的 `dispatchState.compact`、`EventCompactBoundary`、`CompactNative`（`compact_test.go`）都只在 stream-json 這條。ACP 怎麼處理 `/compact` 要確認。
- **`DeniedActions` 記錄：** stream-json 結果會列出被權限擋掉的動作（只寫 log）。
- **既有會話的續接：** 現有 agy 會話的 `agent_session_id` 是 stream-json 的 `--conversation` id。ACP 用 `session/load` 載不載得到這個 id，repo 裡沒有測過的紀錄，要實測。
- `CC_AGY_FORCE_PRINT_TEXT` 的後備只在沒指令時有效。

## 3. 建議做法

這是起點，不是定案。

### 3.1 預設改 ACP

- `Runner.Run` 改成預設 `runACP`，沒有專屬指令時 `_meta.antigravity.systemPrompt.append` 帶空字串或不帶（看 agy 接不接受，實測決定）。
- `conn_agent.go` 對所有 agy 會話都接 `RequestPermission`，不再看有沒有專屬指令。
- 舊 stream-json 留著，用一個開關切回去（環境變數如 `CC_AGY_LEGACY_STREAM_JSON=1`，或設定頁選項，實作者決定）。在程式和 `docs/spec/antigravity-cli.md` 寫明「暫定再留兩個版本，之後刪」，並在 `docs/plan/todo.md` 留一行提醒。
- `CC_AGY_FORCE_PRINT_TEXT=1` 照舊是降級後備。

### 3.2 權限：每次都問，30 分鐘沒人批准就拒絕那一步（暫定）

- 預設權限模式維持 `default`，所以每個需要授權的工具都會跳面板。使用者自己選 `acceptEdits`／`plan`／bypass 時照選擇。
- 等授權 30 分鐘沒人回：選 `reject_once`（沒有的話 `reject_always`）的 optionId，讓 agy 跳過那一步、這一輪繼續，**不要**回 `cancelled`。面板收掉，對話裡留一行說明（例如「30 分鐘沒人批准，已拒絕：<工具名>」）。
- 等授權的時間不要算進整輪 prompt 的 30 分鐘上限（例如 prompt 不設總上限、改成閒置逾時，或等授權時暫停計時，實作者決定）。
- 30 分鐘做成一個常數或設定，名稱看得出是暫定值。

### 3.3 既有會話與其他

- 實測 `session/load` 能不能載入 stream-json 建立的會話。載得到就直接用；載不到時，比照 Kiro 故障交接開新會話附最近對話摘要，或在第一次改走 ACP 時提示使用者，實作者決定，PR 說明寫清楚。
- `/compact`：確認 agy ACP 有沒有對應的做法。沒有的話 `/compact` 這一輪可以繼續走 stream-json，或改用 miniapp 自己的摘要式壓縮，實作者決定。
- 模型清單（`agy models`）、額度、配額警示這些不經 runner 的功能不用動，確認沒壞就好。
- Kiro 不動。

## 4. 驗收

- 沒專屬指令的新 agy 會話走 ACP（log 看得到 `agy acp`），文字、思考、工具卡片正常。
- `default` 模式下，agy 要寫檔或跑指令時跳授權面板，Telegram 有通知；允許後執行，拒絕後不執行、這一輪繼續。
- 授權逾時改短（測試用）後，逾時選的是拒絕選項，這一輪沒有被取消，面板收掉、對話有說明。
- 等授權的時間不會讓整輪 prompt 逾時。
- 舊 stream-json 開關打開時行為和現在一樣。
- 既有 agy 會話（stream-json 建的）升級後可以繼續對話，或照 3.3 的做法交接。
- `go test ./internal/antigravity/ ./internal/ws/` 與 CI 全綠；新增單元測試涵蓋選路、逾時選拒絕、開關。
- 真實 agy CLI 的驗證能做就做，做不到在 PR 說明寫明哪些只有單元測試。

## 5. 交付規則

- 一支 PR，從 main 開分支，不改版本號，不合併。
- 細節由實作者判斷，PR 說明寫出做了哪些選擇，並標明第 1 節兩項是暫定。
- 只有做法會違反第 1 節，或手上的 `agy-acp-spec.md` 和這份有出入時，才停下來問使用者。
