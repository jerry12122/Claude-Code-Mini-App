## Context

每回合 spawn 一個子進程、用後即棄，所以 CLI 內建的排程活不過回合。伺服器已有常駐的計時迴圈（額度自動恢復的 `watchQuota`、任務的 `watchTasks`），也能用內部喚醒身分連上會話的 WebSocket（`wakeSession`）。送出與排隊由 `sessionDispatcher` 在每個會話的 dispatch 鎖內處理。

## Goals / Non-Goals

**Goals:**

- 對既有聊天會話定時送出指令。
- 重啟伺服器不遺失排程，也不重複執行。
- 無人看著時寧可跳過或停下，不自動放行權限。

**Non-Goals:**

- cron 語法。手機上難填。
- 每次開新會話執行。要另外存資料夾、模型、權限，還要清理會話。
- agent 透過 MCP 建立排程。agent 能替自己安排下一次執行，風險需另案評估。
- Shell 模式、Telegram 型會話、Codex Plan 問答模式。
- 指定時區。一律用伺服器電腦的本地時區。

## Decisions

### 時間計算放在純函式套件 schedrules

`internal/schedrules` 只做「給定規則與現在時間，下一次是何時」，不讀時鐘、不碰資料庫，比照 `taskrules`。好處是不用等實際時間就能測邊界（跨日、跨週、日光節約）。替代方案是直接寫在 server 迴圈裡，測試必須注入時鐘與資料庫，較難寫。

### 先推進下次時間再送出

迴圈每 30 秒取出 `next_run_at <= now` 且啟用的排程，在同一筆交易裡推進 `next_run_at`（單次排程改為停用），成功後才送出。送出途中當機只會漏一次，不會重複。錯過多個週期時，下一次時間一律從現在往後算，因此最多補跑一次。替代方案「送成功才推進」在當機時會重複執行指令，對會改檔案的工作較危險。

### 由會話的 dispatch 鎖內決定跑或跳過

新增只接受喚醒身分的 WS 訊息 `schedule_run`，回覆 `schedule_started` 或附原因的跳過。閒置檢查、佇列是否為空、額度守門、清除續接、入列與啟動都在同一把鎖內完成。替代方案是 server 端先查狀態再呼叫 `room_drain`，查完到送出之間使用者可能插入訊息；而且 `room_drain` 遇額度守門會把佇列暫停，留下一則卡住的排程訊息。

### 重新開始只清續接不清紀錄

「每次重新開始」只把 `agent_session_id` 清空並丟掉記憶體中的 live agent session。不可沿用一般重置流程，那會一併刪除訊息與佇列。

### 用下一輪檢查判定成敗

送出時記下 `pending_since`。之後的輪次看到該會話回到閒置且佇列空了，就比較 `last_error_at` 與 `pending_since`：較新算失敗，否則歸零失敗次數。唯一的掛勾是回合被停止時：停止不留錯誤紀錄，收尾流程直接把該會話進行中的排程記為「已中斷」，失敗次數不變。代價是若使用者緊接著手動執行，可能把手動那次的結果算進來。

## Implementation Contract

**行為**

- 到期且會話閒置、佇列空：對話出現排程的指令並開始執行，行為與使用者送出相同。
- 跳過：不送任何訊息，排程記下 `last_result` 與原因（忙碌、佇列有項目、額度守門、桌面更新中、模式不支援）。跳過不算失敗。
- 失敗：回合出錯或喚醒連線失敗時失敗次數加一，滿 3 次停用。
- 需要授權：沿用會話權限模式，停在等待授權並走既有的 Telegram 通知；該排程在會話回到閒置前不再送出。通知對象沿用 `confirmNotifyID`，白名單超過一人時不會有通知。
- 刪除會話時一併刪除它的排程。

**資料**：`schedules` 表：id、session_id、prompt、kind（once／daily／weekly／interval）、run_at、time_of_day、weekdays、interval_minutes、fresh_context、enabled、next_run_at、pending_since、last_run_at、last_result、fail_count、created_at。時間以 UTC 儲存。

**API**（僅擁有者）：`GET /schedules`、`POST /schedules`、`PATCH /schedules/:id`、`DELETE /schedules/:id`。interval 小於 15、單次時間已過去、prompt 空白、會話不存在或類型不支援時回 400 並附中文原因。訪客分享權杖回 401 或 403。重新啟用排程時 fail_count 歸零並重算下次時間。

**畫面**：設定新增「排程」區，列出名稱、會話、規則、下次時間、上次結果，可新增、編輯、啟停、刪除。手機寬度 320px 不水平溢出。

**驗收**：`go test ./internal/schedrules ./internal/db ./internal/server ./internal/ws ./internal/api ./internal/arch`、`node scripts/frontend-layering.test.cjs`、`python scripts/build-css.py --check`，以及手動建立 2 分鐘後的單次排程並重啟伺服器確認只執行一次。

**範圍外**：見上方 Non-Goals。

## Risks / Trade-offs

- [既有會話上下文越積越長、花費增加] → 提供「每次重新開始」。
- [`default` 權限模式半夜卡在授權] → 建立表單上提示，並建議替定期工作開專用會話。
- [伺服器或桌面版沒開就不跑] → 畫面寫明；啟動後最多補一次。
- [喚醒連線逾時但指令其實已送出] → 下次時間已推進，不會重送；只可能誤記一次失敗。
