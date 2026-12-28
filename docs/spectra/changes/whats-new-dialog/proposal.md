## Why

更新後沒有任何提示。需要使用者動手的事（例如重新複製範例外掛）只寫在 CHANGELOG，多數人看不到。

## What Changes

- 更新到新版後，擁有者第一次打開時看到一次「這次有什麼不一樣」彈窗。
- 內容分三區：需要你處理、新功能、安全修正；另附完整版本說明的連結。
- 「看過了」記在伺服器，任一裝置看過就不再跳。
- 內容是隨程式打包的手寫重點，不連網抓取。

## Capabilities

### New Capabilities

- `whats-new-dialog`: 更新後只顯示一次的版本重點彈窗。

### Modified Capabilities

（無）

## Impact

- Affected specs: whats-new-dialog
- Affected code:
  - New: internal/whatsnew/whatsnew.go, internal/whatsnew/notes.json, internal/api/whats_new.go, internal/static/js/ui/WhatsNewDialog.js
  - Modified: internal/server/routes.go, internal/db (一筆設定值), internal/static/index.html, docs/spec/backend-architecture.md, CHANGELOG.md
