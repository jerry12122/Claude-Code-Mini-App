## Why

要讓 agent 定期做事（例如每天早上檢查 PR），現在只能靠人在手機上按時送訊息。CLI 內建的排程機制在這裡不可靠：每回合跑完子進程就結束，所以排程必須由 Miniapp 伺服器掌管。

## What Changes

- 可以替既有的聊天會話建立排程：到時間由伺服器自動送出指定的指令，結果照常留在對話裡。
- 時間型態：單次、每天、每週指定幾天、每 N 分鐘（N 至少 15）。時區用伺服器電腦的時區。
- 每個排程可勾「每次重新開始」：執行前清掉該會話的續接 session id，對話紀錄保留。
- 會話忙碌、佇列有東西、或額度守門擋下時，這一次跳過並記下原因。
- 伺服器沒開時錯過的排程，啟動後最多補跑一次。
- 執行連續失敗 3 次自動停用該排程。
- 設定畫面新增「排程」區：列出、新增、編輯、停用、刪除，看得到下次執行時間與上次結果。

## Capabilities

### New Capabilities

- `scheduled-messages`: 由伺服器在指定時間對既有會話送出指令，含時間計算、跳過條件、失敗停用與管理介面

### Modified Capabilities

(none)

## Impact

- Affected specs: scheduled-messages（新增）
- Affected code:
  - New: internal/schedrules/schedrules.go, internal/db/schedule.go, internal/server/schedule.go, internal/ws/schedule.go, internal/api/schedules.go, internal/static/js/ui/ScheduleSettings.js
  - Modified: internal/db/db.go, internal/server/room.go, internal/server/routes.go, internal/ws/conn_dispatch.go, internal/static/js/ui/SettingsModal.js, internal/static/index.html, internal/arch/arch_test.go, CHANGELOG.md
- API：新增排程的 CRUD 端點，僅限擁有者登入。
- 不新增外部依賴。
