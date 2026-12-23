# 任務模式（總管＋任務）需求與目前進度

狀態：規劃中。main 上已有前兩塊（#75 前端畫面、#76 純邏輯），還不能用。

> **這份文件不取代詳細規格。** 細節與步驟順序以使用者的 `miniapp-spec.md` 為準，agy 的部分以 `agy-acp-spec.md` 為準。
> 這兩份目前**不在這個 repo 裡**（2026-12-23 查過 main 與所有遠端分支，都沒有這兩個檔名）。
> 接手實作前請先向使用者取得這兩份規格。這份文件和規格有出入時，以規格為準，並先問使用者。

## 1. 使用者的需求（原話整理，2026-12-23）

下面照使用者的原話記錄，不另外加需求。

### 為什麼要改

現在的工作室不好用。PM 思考或等人的時候會卡住，多次來回很花 token，脈絡也有問題。

### 要的樣子（類似 Claude Duet）

1. 一個總管加很多任務。總管派完工就結束，不會被任務卡住。
2. 一個主題一個任務，一個任務一個 agent，像一個 PR，各有獨立的會話和脈絡。
3. 任務可以繼承，接續上一個任務的結論和設定，不複製整段對話。
4. 每個任務的 agent 和模型由我選。
5. 新開的 agent 是匿名的，只出現在成員裡，不進左側列表。
6. 側邊欄做成類似 Claude Duet 的樣子。
7. 我也可以直接進任務，跟那個 agent 對話。
8. 就算不用工作室，一般會話之後也要能插話。

### 已經決定的

- 同一個資料夾的任務先排隊，一次跑一個。
- 舊工作室先保留，和新模式並存。
- agy 全面改走 ACP，整件事由 Claude 做。
- Kiro 先不動。
- 產出區（類似 artifact）之後再規劃，這次不做。
- 修改用 PR 交，照規格的順序，一次一個。

### 還沒定（不是定案）

- 能不能讓 CLI 行程常駐。插話要靠它，所以排在任務模式後面。
- agy 的權限預設。規格先寫每次都問，30 分鐘沒人批准就拒絕那一步。
- agy 的舊 stream-json 什麼時候刪。規格先寫再留兩個版本。

### 其他

細節以 miniapp-spec.md 和 agy-acp-spec.md 為準，agy 的部分看後者。步驟 3 起要等階段 0 進 main。這段和規格有出入的話，先問使用者。

## 2. main 上目前有的（2026-12-23，main = `8e6acce`）

### #75 任務側邊欄與任務頁（`eaec96e`，PR 裡稱 F1）

只改前端，後端沒有對應的 API，所以平常看不到。

- 只有 `GET /rooms` 的項目帶 `mode: "tasks"` 時才走新畫面（`internal/static/js/hooks/useTasks.js` 開頭註解）。後端目前不送這個欄位，所以使用者看到的仍是舊工作室。
- 前端會打 `GET/POST /rooms/:id/tasks`、`GET /tasks/:id`、`POST /tasks/:id/:action`，以及 `/events` 的 `tasks_changed`。**後端都還沒有這些路由和事件**（`internal/` 的 Go 程式碼裡查不到）。測試用的是假回應（`scripts/tasks-ui.test.cjs`、`scripts/tasks-ui.test.py`）。
- 畫面內容：
  - 側欄任務列表：「需要你」排最上面，完成的收合（`TasksSection.js`）。
  - 任務頁：標題、狀態、agent、模型，停止／完成／重新打開，中間沿用 `ChatView` 接任務的 `session_id`（`TaskView.js`）。
  - 成員欄：目前與已離開的 agent（`TaskMembers.js`）。
  - 新增任務對話框：標題、目標、agent、模型、思考強度、權限、資料夾（`TaskFormModal.js`）。
  - 六種畫面狀態：`queued`、`running`、`needs_you`、`result`、`done`、`stopped`。

### #76 任務規則純邏輯（`8e6acce`，PR 裡稱 B1）

`internal/taskrules`，L0 套件，不碰資料庫、行程與時鐘。**目前沒有任何程式呼叫它**（只在 `internal/arch/arch_test.go` 登記層級）。

- 排程（`schedule.go`）：`NextToRun`／`CanStart`。全域與每種 agent 上限由參數傳入；同一資料夾一次一個，雙方都標 `parallel_ok` 才同時跑；先進先出，被擋住的不擋後面的。
- 狀態（`state.go`）：資料庫只存四種 phase（`queued`／`active`／`done`／`stopped`），`ScreenState` 換算成上面六種畫面狀態；`Transition` 拒絕不合法的變更。
- 脈絡包（`context.go`）：目標、使用者原話、父任務結論（最多 2,000 字，超長保留結尾）、共同約定（最多 2,000 字）、資料夾與分支。這是需求 3「繼承結論和設定」的組裝邏輯。
- 合併回報（`report.go`）：3 秒內的結果合成一次。

### agy（`internal/antigravity`）

- 已有 ACP 程式（`acp.go`、`acp_runner.go`、`acp_session.go`）。
- `Runner.Run` 預設走 stream-json。只有會話有 system instruction 時才走 ACP（`runner.go` 第 35 行；instruction 來自會話自己的設定，或全域指示設為原生模式時，見 `internal/ws/instruction.go` 的 `nativeSystemInstruction`）。
- 所以「agy 全面改走 ACP」還沒做。

### 插話（需求 8）

- 現在一般會話執行中送的訊息會進佇列，回合結束後再送；「立刻執行」會中斷目前回合再送新訊息（`internal/ws/taskmanager.go` 的 `taskInterruptForRunNow`）。
- 每則訊息開一個 CLI 子程序（見 `CLAUDE.md`「架構決策」），沒有常駐行程，所以做不到回合進行中把訊息塞進同一個行程。

## 3. 還缺什麼（對照需求）

規格不在 repo，下面只依需求排列，**不是步驟順序**。順序請照 `miniapp-spec.md`。

| 需求 | 目前 | 還缺 |
|---|---|---|
| 1 總管派工就結束 | 無 | 總管派工的流程與工具；總管不等任務結果、結果回來時再叫醒或合併回報（`taskrules.ReportBatch` 已有，未接上） |
| 2 一個任務一個 agent、獨立會話 | 前端畫面已有 | 任務資料表（phase、所屬空間、session、父任務、結論等）；建立任務時開新會話；`/rooms/:id/tasks`、`/tasks/:id` 等 API 與 `tasks_changed` 事件；後端送 `mode: "tasks"` |
| 3 任務繼承 | `taskrules.BuildContext` 已有 | 結論從哪裡取、存在哪裡；建立子任務時把脈絡包當第一則訊息或指示送進新會話；設定（agent、模型、權限、資料夾）沿用 |
| 4 agent 和模型由使用者選 | 新增任務對話框已有欄位 | 後端照選擇建立會話 |
| 5 匿名 agent 只在成員裡 | 成員欄已有 | 任務會話不出現在左側一般會話列表；成員進出紀錄（`left_at`） |
| 6 側邊欄像 Claude Duet | 任務列表已有 | 依規格確認還差哪些 |
| 7 直接進任務對話 | 任務頁中間是 `ChatView` | 接上真實 session 後驗證 |
| 8 一般會話能插話 | 只有佇列與「立刻執行」 | 依賴 CLI 常駐（未定，排在任務模式後面） |
| 同資料夾排隊 | `taskrules.NextToRun` 已有 | 接上真正的排程器：任務結束時挑下一個並啟動 |
| 舊工作室並存 | 前端已用 `mode` 分流 | 後端兩種空間並存 |
| agy 全面走 ACP | ACP 程式已有，預設仍是 stream-json | 預設改 ACP、權限詢問與 30 分鐘逾時拒絕（未定）、舊 stream-json 保留期（未定）。細節看 `agy-acp-spec.md` |

不在這次範圍：Kiro、產出區（artifact）。

## 4. 交付規則

- 一次一支 PR，照規格的步驟順序。
- 步驟 3 起要等階段 0 進 main。
- 和規格或這份需求有出入時，先問使用者，不自行決定。
