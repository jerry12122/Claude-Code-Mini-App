# 任務模式（總管＋任務）需求、做法與 PR 順序

狀態：規劃中。main 上已有前兩塊（#75 前端畫面、#76 純邏輯），還不能用。

> **這份文件夠開工。** 目標在第 1 節，現況與缺口在第 2、3 節，建議做法與 PR 順序在第 4、5 節，細節由實作者自己判斷（第 6 節）。
> 使用者另有詳細規格 `miniapp-spec.md`（agy 的部分是 `agy-acp-spec.md`），目前不在 repo 裡（2026-12-23 查過 main 與所有遠端分支）。
> 手上有這兩份的話，細節與順序以規格為準；沒有也不用等。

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

（2026-12-23 使用者後來補充：有目標和方法的話，可以讓實作者自己判斷。所以沒有規格時照這份文件做，見第 6 節。）

### 後來加的需求（2026-12-23）

- 開機自啟。（使用者原話：「然後新的需求 開機自啟」。和任務模式無關，自成一支 PR，見第 5 節。）

## 2. main 上目前有的（2026-12-23，main = `8e6acce`）

### #75 任務側邊欄與任務頁（`eaec96e`，PR 裡稱 F1）

只改前端，後端沒有對應的 API，所以平常看不到。

- 只有 `GET /rooms` 的項目帶 `mode: "tasks"` 時才走新畫面（`internal/static/js/hooks/useTasks.js` 開頭註解）。後端目前不送這個欄位，所以使用者看到的仍是舊工作室。
- 前端會打 `GET/POST /rooms/:id/tasks`、`GET /tasks/:id`、`POST /tasks/:id/:action`，以及 `/events` 的 `tasks_changed`。**後端都還沒有這些路由和事件**（`internal/` 的 Go 程式碼裡查不到）。測試用的是假回應（`scripts/tasks-ui.test.cjs`、`scripts/tasks-ui.test.py`）。
- 畫面內容：
  - 側欄任務列表：「需要你」排最上面，完成的收合（`TasksSection.js`）。
  - 任務頁：標題、狀態、agent、模型，停止／完成／重新打開（動作名稱 `cancel`／`done`／`reopen`），中間沿用 `ChatView` 接任務的 `session_id`（`TaskView.js`）。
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

### 開機自啟

- 目前沒有。程式碼、安裝程式和文件裡都查不到開機啟動的設定（登錄檔 `Run`、工作排程器、啟動資料夾都沒有）。
- 桌面版（`cmd/desktop/main_windows.go`）在同一個行程裡跑伺服器，有系統匣（開啟視窗、檢查更新、結束），也有單一執行個體；關視窗會 `Hide()` 縮到系統匣。目前沒有「啟動時直接縮在系統匣」的參數。
- 安裝程式（`scripts/release/windows-installer.iss`）只建開始功能表捷徑和可選的桌面捷徑，沒有開機啟動選項。
- 純伺服器版（`cmd/server`）沒有服務安裝或開機設定。

## 3. 還缺什麼（對照需求）

下面依需求排列，做法見第 4 節，順序見第 5 節。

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
| 開機自啟 | 無 | 開機啟動的開關、啟動時縮在系統匣 |

不在這次範圍：Kiro、產出區（artifact）。

## 4. 建議做法（後端設計）

這是起點，不是定案。名稱、欄位和拆法可以照程式碼實際情況調整。

### 4.1 資料

- **`rooms.mode`**：`'workroom'`（預設，舊工作室）或 `'tasks'`。`GET /rooms` 每個項目帶 `mode`，建立空間時可選。舊工作室的資料和行為不動。
- **總管**：任務空間沿用 `room_members` 的 `pm` 角色，就是一個普通會話。不新增特殊行程。
- **`tasks` 表**（每個任務一列）：
  - 識別：`id`、`room_id`、`parent_id`（繼承來源，可空）、`session_id`（這個任務的 agent 會話）。
  - 使用者給的：`title`、`goal`、`user_text`（使用者原話）、`agent_type`、`model`、`effort`、`permission_mode`、`work_dir`、`branch`、`parallel_ok`。
  - 狀態：`phase`（`queued`／`active`／`done`／`stopped`，和 `taskrules` 一致）、`result_text`、`result_at`、`revision`（每次改動 +1，前端送回來比對，不符回 409）、`created_by`（使用者或總管）、`created_at`、`updated_at`。
  - 畫面狀態不存，每次用 `taskrules.ScreenState(phase, 會話狀態, result_text != "")` 算。
- **`task_members`**：`task_id`、`session_id`、`agent_type`、`model`、`joined_at`、`left_at`。前端成員欄讀 `task.agents`。
- **任務會話不進左側列表**（需求 5）：在 `sessions` 加 `task_id`（或同等的標記），`GET /sessions`、`sessions_changed` 和 MCP `list_sessions` 都排除有標記的會話。會話名稱用匿名的預設名稱（例如 agent 類型加編號）。
- **共同約定**：沿用 `room_memos`。

### 4.2 API（照 #75 前端已經在打的）

- `GET /rooms/:id/tasks` → `{ tasks: [...], needs_you, unread }`
- `POST /rooms/:id/tasks`，body 是 `title`、`goal`、`agent_type`、`model`、`effort`、`permission_mode`、`work_dir`（前端 `taskFormBody`），再加可選的 `parent_id`。
- `GET /tasks/:id` → 任務本身加 `agents`、`session_id`、`state`、`phase`、`revision`。
- `POST /tasks/:id/cancel`、`/done`、`/reopen`，body `{ revision }`。`cancel` 會中斷會話並把 phase 改成 `stopped`。
- `/events` 廣播 `{ type: "tasks_changed", room_id, task_id }`。前端已經會轉發這個事件。
- 前端欄位以 `useTasks.js`、`TaskView.js`、`TaskMembers.js`、`TaskFormModal.js` 為準。

### 4.3 建任務與排程

- 建任務時就建好會話（前端才有 `session_id` 可以接 `ChatView`），phase 是 `queued`，先不送訊息。
- 排程器在這些時候跑一次：建任務、任務會話變閒置、任務 `done`／`cancel`／`reopen`、伺服器啟動。
  - 佔用中：phase 是 `active` 且會話正在跑（執行中或等授權）。只等使用者按「完成」的任務不佔資料夾。
  - 等待中：phase 是 `queued`，依建立順序。
  - 呼叫 `taskrules.NextToRun(佔用中, 等待中, limits)`，對挑出的任務做 `queued → active`，再把第一則訊息送進它的會話。
  - `limits`（全域、每種 agent）放設定，預設值自己判斷。
- 第一則訊息用 `taskrules.BuildContext` 組：目標、使用者原話、父任務結論、共同約定、資料夾與分支。

### 4.4 繼承（需求 3）

- 建任務時帶 `parent_id`。沒有另外指定的設定（agent、模型、思考強度、權限、資料夾、分支）都沿用父任務。
- 開新會話，不搬對話紀錄。父任務的 `result_text` 經 `BuildContext` 放進第一則訊息。
- 前端的「接續這個任務」入口 #75 還沒有，要補在任務頁。

### 4.5 總管怎麼派工、怎麼結束（需求 1）

- 任務空間的總管拿到一組任務工具（加在 `internal/mcp/room.go` 那一套）：`create_task`（欄位同 4.2，加 `user_text`、`parent_id`、`parallel_ok`）、`list_tasks`、`get_task`。**都不阻塞**，`create_task` 建好就回 `task_id`。
- 總管的指示寫明：派完工就結束這一輪，不等、不輪詢。沒有 `ask_session` 那種阻塞工具可用。
- 需求 4「agent 和模型由我選」：總管只能用使用者在訊息裡說的，或使用者在空間設定裡設的預設值，不自己挑。使用者也可以直接用新增任務對話框建任務，不經總管。

### 4.6 結果怎麼回來

- 任務會話一輪結束、會話閒置時，把最後一則 agent 回覆存成 `result_text`，畫面狀態變 `result`，廣播 `tasks_changed`。
- 同時把這筆結果丟進 `taskrules.ReportBatch`（3 秒視窗）。到期後合成一則訊息送進總管會話的佇列，總管被喚醒、看結果、回使用者或再派工，然後再結束。做法參考舊工作室的 `DeliverRoomReports`。
- 等授權或有問題要問使用者時，畫面狀態是 `needs_you`，由會話狀態算出，不另外存。
- 伺服器重啟時，`active` 但會話被中斷的任務保留 phase，標示中斷，由排程器重新判斷。

### 4.7 開機自啟

- 桌面版的「設定 → 一般」加「開機時自動啟動」開關，預設關，只在桌面版裡顯示。打開時寫 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`，指向目前的桌面 exe，加一個讓視窗直接縮在系統匣的參數（要新增）；關掉時刪掉這個值。
- 安裝程式可加一個預設不勾的「開機時自動啟動」選項；解除安裝時刪掉這個值。
- 安裝版的 exe 路徑固定。可攜版用開關當下的 `os.Executable()`；exe 被搬走時，設定頁顯示路徑已失效。
- 純伺服器版（`cmd/server`）先不做，需要的話在文件裡寫工作排程器或 systemd 的範例。

## 5. PR 順序

一次一支，照順序。`miniapp-spec.md` 的步驟順序不同的話，照規格。

1. **任務資料、API 與排程：** 4.1、4.2、4.3。後端送 `mode: "tasks"`，可以建任務空間，#75 的畫面接上真資料；任務會話不進左側列表；同資料夾排隊用 `taskrules.NextToRun`。排程放在這支，因為任務模式一上線就要遵守「同一個資料夾一次跑一個」。
2. **繼承：** 4.4。帶 `parent_id` 建任務、沿用父任務設定、`BuildContext` 帶入父任務結論，任務頁加「接續這個任務」。
3. **總管派工與合併回報：** 4.5、4.6。總管的任務工具、不阻塞的派工、結果合併後送回總管。
4. **agy 預設改走 ACP：** 使用者說這件事由 Claude 做，不在 Grok 的範圍。細節看 `agy-acp-spec.md`。權限預設和 stream-json 保留期是未定項目，做到那裡要先問使用者。
5. **開機自啟：** 4.7。和任務模式無關，不用等前面幾支，可以排在任何一支之後。
6. **插話（需求 8）：** 要等「CLI 行程能不能常駐」決定，排在任務模式後面，現在不做。

## 6. 交付規則

- 每支 PR 開之前先看這份文件和 main 的最新程式碼。
- 細節由實作者自己判斷，在 PR 說明裡寫出做了哪些選擇。
- 只有這兩種情況才停下來問使用者：
  - 碰到第 1 節「還沒定」的三項：CLI 行程常駐、agy 權限預設、agy 舊 stream-json 什麼時候刪。
  - 做法會違反第 1 節使用者講過的需求或已決定的事。
  - 手上有 `miniapp-spec.md`／`agy-acp-spec.md`，而且它們和這份文件有出入（使用者的原話是「這段和規格有出入的話，先問我」）。照規格做時，步驟 3 起要等階段 0 進 main。
- 產出區（artifact）和 Kiro 不在這次範圍。
