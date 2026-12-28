## 1. 後端

- [x] 1.1 依已看版本與目前版本回傳重點，支援全新安裝與跳版。對應需求「The owner sees unseen release highlights once」「Fresh installations see nothing」；設計「重點內容手寫」「要顯示哪些版本」「沒有紀錄時」。驗證：`internal/whatsnew` 表格測試照規格的 Example。
- [x] 1.2 提供讀取與標記已看的 API，訪客被拒。對應需求「Only the owner gets the dialog」；設計「記錄位置」。驗證：API 測試涵蓋擁有者與訪客；`go test ./internal/arch/` 通過。[after: 1.1]

## 2. 介面

- [x] 2.1 彈窗依確認過的版面顯示三區與完整說明連結，任何關閉方式都標記已看。對應設計「彈窗行為」。驗證：前端測試；320px 無水平溢出。[after: 1.2]
- [x] 2.2 `notes.json` 填入 0.35.0 的重點（重新複製 english-coach、自動審查模式、訪客限制），CHANGELOG 加上說明。驗證：隔離環境用舊資料庫啟動看到一次，重新整理後不再出現。[after: 2.1]
