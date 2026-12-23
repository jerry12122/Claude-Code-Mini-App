# 插話（回合進行中把訊息送進正在跑的 agent）：需求、現況與做法

狀態：規劃中，main 上沒有。這是任務模式需求 8（`docs/plan/todo/task-mode.md`），使用者 2026-12-23 說「插話 要做」，和其他項目一起做，不再排到最後。

> **這份文件夠開工。** 需求在第 1 節，現況在第 2 節，各 agent 能不能做在第 3 節，建議做法和 PR 拆法在第 4、5 節，驗收在第 6 節。
> 細節由實作者自己判斷（第 7 節）。使用者另有 `miniapp-spec.md`，目前不在 repo 裡；手上有的話以它為準，和這份有出入時先問使用者。

## 1. 使用者的需求

- 原話（2026-12-23）：「就算不用工作室，一般會話之後也要能插話。」「插話 要做」。
- 使用者先前把插話和「CLI 行程能不能常駐」綁在一起（「插話要靠它」）。2026-12-23 說要做，所以這份文件把「為了插話讓 CLI 在一個回合裡保持開著、可以繼續寫入」當成已決定。
- 插話的意思：agent 正在跑一個回合時，使用者送的訊息直接交給這個回合，agent 不必停下來、不必等這一輪結束。現有的「排隊」和「立刻執行」（中斷再送）不算插話。

## 2. main 上目前有的（2026-12-23，main = `8e6acce`）

- 回合進行中送的訊息進佇列，回合結束才送（`internal/ws/conn_queue.go`、`internal/ws/dispatch.go`）。
- 「立刻執行」（`queue_run_now`）：中斷目前回合，以新訊息 resume，並在前面加上 `runNowNotice`「上一輪回覆已被使用者中途打斷，以下為新指示。」（`dispatch.go`）。支援的 agent 由 `supportsRunNow` 決定：claude、codex、cursor、antigravity。
- Claude runner（`internal/claude/runner.go`）：`claude -p … --output-format stream-json`，prompt 用 `cmd.Stdin = strings.NewReader(opts.Prompt)` 一次寫完就結束 stdin，沒有 `--input-format stream-json`。
- Codex 預設走 `codex exec --json`（單向）；app-server（雙向 JSON-RPC，有 `turn/start`、`turn/interrupt`）只在提問／Plan 模式用（`internal/codex/runner.go`、`app_server_protocol.go`）。
- kiroacp、agy acp：ACP，一輪就是一個 `session/prompt` 請求。cursor、kiro（非 ACP）：單向。
- 架構限制：`CLAUDE.md`「架構決策（不得更動）」寫「每條訊息 spawn 一個子進程，用後即棄」。`docs/spectra/changes/archive/2026-12-01-queue-run-now/design.md` 因為這條決定不做 steer，並記了一個未驗證的回報：「回合中途送進 stdin 的訊息不會寫入 Claude 的歷史檔」。

## 3. 插話需要什麼、和 agent 主機的關係

### 只需要「這一輪的 stdin 不要關」，不需要跨回合常駐

插話只要求 agent 在**一個回合期間**還能收新訊息。做法是回合開始時照舊 spawn，但輸入改成可以持續寫的通道，回合結束（收到 result）才關掉。每個回合仍是一個子程序、回合結束就收掉、下一輪照舊 `--resume`。

所以插話**不依賴**「常駐 agent 主機」（2026-12-21 的規格「miniapp agent 主機規格與 PR 順序」，做法 2，9 支 PR，目前只在 Claude Doc、不在 repo）。那份規格解決的是「更新或重啟主程式時回合不中斷」，和插話是兩件事：

- 插話不用等主機；主機也不用等插話。
- 之後做主機時，主機的 `write`／`close_stdin` 方法（規格裡已經有）剛好就是插話要的「回合中寫 stdin」，兩者相容。主機那邊要記得：插話寫進 stdin 的內容也要進交錯紀錄，重播時才能重建。
- 這次不做主機。

### 各 agent 能不能插話（要實測，下表是起點）

| agent | 可能的做法 | 要先確認的事 | 不能時 |
|---|---|---|---|
| Claude | `--input-format stream-json`，回合中把 `{"type":"user",…}` 寫進 stdin（`docs/spec/claude-code-cli.md` 第 137、173 行） | 回合中寫入的訊息何時被讀（下一個工具之間，或要等這輪結束）；是否寫進 Claude 的對話紀錄檔，下次 `--resume` 還看得到；寫完後 stdin 何時關、`result` 怎麼判斷是最後一個 | 退回排隊／立刻執行 |
| Codex | app-server 協定裡有沒有在進行中的 turn 追加輸入的方法（依安裝版本的 schema，`app_server_schema.go`） | 有的話要把一般對話也改走 app-server，範圍大，先評估 | 退回排隊／立刻執行 |
| kiroacp、agy acp | ACP 協定沒有回合中追加輸入 | 確認目前的 kiro-cli／agy 有沒有自訂擴充 | 退回排隊／立刻執行 |
| cursor、kiro、codex exec | 單向，無法 | — | 退回排隊／立刻執行 |

## 4. 建議做法

這是起點，不是定案。

### 4.1 共用

- runner 宣告自己能不能插話（例如 `agent.Runner` 加一個可選介面 `Steerer`，或 `agent.RunOptions` 帶一個 `Steer <-chan string`），ws 依此決定。
- ws：回合進行中收到新的 WS 訊息類型（例如 `steer`），若這個 runner 支援，交給正在跑的回合；不支援或回合剛好結束，就照現在進佇列，並回一個明確的回應讓前端知道走了哪條路。
- 插話的訊息照一般使用者訊息存進 DB、顯示在聊天裡（標成「插話」），順序依送出時間，畫面上要看得出它是在這一輪中途送的。
- 佇列、「立刻執行」、停止鍵、授權卡、提問卡都照舊。等授權或提問時插話怎麼處理（擋住、或先排隊）由實作者決定。
- 工作室（舊）和任務模式的任務會話都是一般會話，自動有插話；不用另外做。

### 4.2 Claude（第一支）

- 改成 `--input-format stream-json`，第一則 prompt 也用 stream-json 的 user 訊息寫入，回合中保持 stdin 開著，收到最後的 `result` 後關 stdin、等程序結束。
- 先用真的 claude CLI 實測第 3 節表格裡的三件事，把結果寫進 PR 說明與 `docs/spec/headless.md` 或 `docs/spec/claude-code-cli.md`。
- 若插話的訊息不會進 Claude 的對話紀錄（下次 resume 看不到）：在下一輪 prompt 前面補上「上一輪中途使用者說了：…」之類的摘要，或改用別的方式補齊，實作者判斷並寫清楚。
- `--permission-prompt-tool`、`--mcp-config`、`--resume`、`--append-system-prompt` 等現有旗標都要照舊有效。
- 更新 `CLAUDE.md` 的「架構決策」：仍是每個回合一個子程序、用 `--resume` 續接、不用 PTY，但 Claude 的輸入改成 `--input-format stream-json`，回合中 stdin 保持開著以支援插話。註明是使用者 2026-12-23 的決定。

### 4.3 前端

- 回合進行中，輸入框送出時：runner 支援插話就預設插話；另外保留「排隊」和「立刻執行」兩個選項（現有的佇列 UI）。不支援的 agent 維持現在的行為，並在輸入框附近說明這個 agent 不能插話。
- 手機與桌面都要能用。

## 5. PR 拆法

1. **插話共用骨架 + Claude：** 4.1、4.2、4.3。Claude 之外的 agent 都走「不支援」的路。
2. **其他 agent（看實測結果）：** 第 3 節表格裡 Codex、ACP 的確認結果；做得到才做，做不到就只在文件寫明原因，這支可以只改文件或不開。

第 1 支和任務模式（#78）沒有依賴，可以平行做；會碰到同樣的檔案（`internal/ws/`、`ChatView.js`），後合的要 rebase。

## 6. 驗收

- Claude 會話跑一個長回合（例如讀很多檔案）時送一則插話，agent 在這一輪內回應了插話的內容，不用等這輪結束、也沒有被中斷。
- 插話的訊息在聊天裡顯示在正確位置，重新整理後還在；下一輪 resume 時 agent 記得這則訊息（或照 4.2 的補法補上）。
- 授權卡、提問、停止、立刻執行、佇列在 Claude 會話裡都照舊正常。
- 不支援插話的 agent 送出時照舊排隊，畫面有說明。
- 現有 claude runner 測試全過，新增插話的單元測試（假 claude 腳本讀 stdin 多則訊息）；CI 全綠。
- 真實 claude CLI 的驗證能做就做，做不到在 PR 說明寫明，由使用者實機驗。

## 7. 交付規則

- 從 main 開分支，不改版本號，不合併。
- 細節由實作者判斷，PR 說明寫出做了哪些選擇和第 3 節的實測結果。
- 只有做法會違反第 1 節，或實測發現 Claude 也做不到真正的插話時，才停下來問使用者。
