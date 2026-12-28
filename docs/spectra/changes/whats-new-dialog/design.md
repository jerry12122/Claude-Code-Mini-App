## Context

版本號在 `internal/version`。桌面版只在更新**之前**於設定頁顯示版本說明；更新之後沒有提示。CHANGELOG 在 repo 根目錄，內容對使用者太長。版面已於 2026-12-28 以示意圖確認。

## Goals / Non-Goals

**Goals**

- 需要使用者處理的事，更新後看得到一次。

**Non-Goals**

- 不做版本歷史頁、不抓網路、不自動更新外掛。
- 不取代 CHANGELOG 與 Release 說明。

## Decisions

### 重點內容手寫

`internal/whatsnew/notes.json` 依版本列出 `action`、`features`、`security` 三個字串清單，用 `go:embed` 打包。沒有重點的版本不寫項目。解析 CHANGELOG 會帶出太多細節。

### 要顯示哪些版本

取「上次看過的版本」之後、目前版本以內的所有項目。同一區跨版本合併，新版在前，所以跳版升級不漏掉「需要你處理」。版本號按三段整數比較。

### 沒有紀錄時

資料庫沒有任何會話視為全新安裝：直接記為目前版本，不跳。有會話視為升級：顯示所有不高於目前版本的項目。

### 記錄位置

存伺服器資料庫一筆值。API 只給擁有者。

### 彈窗行為

用原生 `<dialog>`。「知道了」、Esc、返回手勢任何一種關閉都算看過。訪客分享頁不請求也不顯示；有應用程式鎖時解鎖後才顯示。空的區塊整塊不顯示。

## Implementation Contract

- `GET /whats-new` 回傳 `{version, action, features, security}`；沒有要顯示的內容時三個清單皆空。
- `POST /whats-new/seen` 把紀錄設為目前版本。
- 讀取或寫入失敗時不顯示彈窗、不擋住其他操作。

## Risks / Trade-offs

- 發版時要記得更新 `notes.json`；漏寫就不跳。
- 本功能若晚於 v0.35.0 發佈，`notes.json` 仍要含 0.35.0 的項目，晚一版也看得到。
