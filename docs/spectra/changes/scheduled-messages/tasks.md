## 1. 時間與資料

- [x] 1.1 時間計算放在純函式套件 schedrules：Next run time uses server local time（once／daily／weekly／interval）。驗證：新的表格測試涵蓋規格中的週一週五範例、跨日與 interval 下限；`go test ./internal/schedrules ./internal/arch` 通過（新套件登記在分層檢查）
- [x] 1.2 `schedules` 表與存取方法，含取出到期項目時同一交易推進下次時間（先推進下次時間再送出），刪會話連帶刪排程。驗證：`go test ./internal/db` 涵蓋 Due schedules run at most once 的兩個情境與連帶刪除 [after: 1.1]

## 2. 執行

- [x] 2.1 喚醒連線送 `schedule_run` 由會話的 dispatch 鎖內決定跑或跳過：閒置才送出；Busy or guarded sessions are skipped 時不入列、回原因。非喚醒連線送此訊息無效。驗證：`go test ./internal/ws` 涵蓋忙碌、佇列非空、額度守門、桌面更新中、一般連線被拒
- [x] 2.2 重新開始只清續接不清紀錄：Fresh context keeps history，Scheduled runs keep session permissions。驗證：ws 測試確認續接 id 清空而訊息與佇列數不變，且 default 模式遇拒絕時停在等待授權 [after: 2.1]
- [x] 2.3 伺服器每 30 秒處理到期排程，用下一輪檢查判定成敗，Repeated failures disable a schedule。驗證：`go test ./internal/server` 以假時鐘確認補跑一次、跳過不計失敗、連三次失敗停用 [after: 1.2, 2.2]

## 3. 介面

- [x] 3.1 Owner manages schedules 的 CRUD 端點與輸入驗證，重新啟用時歸零失敗次數。驗證：`go test ./internal/api` 涵蓋各 400 情境與訪客被拒 [after: 1.2]
- [x] 3.2 設定新增「排程」區：清單、表單、啟停、刪除、下次時間與上次結果，表單提示權限模式與「伺服器要開著」。驗證：`node scripts/frontend-layering.test.cjs`、`python scripts/build-css.py --check`，瀏覽器在 320px 與桌面寬度手動建立與刪除 [after: 3.1]

## 4. 收尾

- [x] 4.1 端到端驗收並在 CHANGELOG 記一條。驗證：隔離環境（假 CLI、獨立資料庫）建立 2 分鐘後的單次排程，到時執行；重啟伺服器後不重複執行 [after: 2.3, 3.2]
