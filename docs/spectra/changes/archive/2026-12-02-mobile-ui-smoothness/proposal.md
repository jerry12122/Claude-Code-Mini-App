## Why

依據 `#284` 獨立審查（`D:/Temp/miniapp-kiro-review-20261201/mobile-review/report.md` 與 `result.json`）對 `HEAD 88ac5006310d3b0b636dcbe80a6f2ae4d98400dc` 與原 `Task 1.1` 基線腳本（`scripts/mobile-ui-smoothness.test.py`）之重跑與 mutant 探測結果，原計畫部分假設已被證據推翻：

1. **原 `sheet` 與 `keyboard` 存在誤判與漏測**：原測試將進場動畫起始幀（實測 `bottom=867px`，即 `510 + 357` 的 `ra-tools-slide-up` 起點）與 `focusin` 立即套用 `.ra-kb-open` 之 iOS 防捲動保護誤記為缺陷；同時實測已暴露真實跳高缺陷（`visualViewport` 由 `510` 恢復 `844` 時 `--tools-height` 由 `357px` 跳升至 `590.8px`，抽屜高度由 `357px` 跳為 `452.2px`），且僅檢查 `data-closing` 屬性的 `sheet_attr_only` mutant 可通過原 fallback 斷言。
2. **原 `streaming` 屬未證實假說且斷言有漏洞**：原標稱「20Hz / 60Hz」實測發送率僅約 `16.1Hz` / `32.3Hz`，未量測長訊息 `parseMarkdown` 成本，且「完全不跟隨（`nofollow`）」mutant 也能通過原測試；`VirtualMessages` 的 layout effect 已於繪製前設定 `scrollTop` 貼底。
3. **原 `revisit` 生命週期防護為空轉常數**：`revisit` 確為有效 RED（切換回訪顯示「載入對話中…」，在 450ms mock 延遲下實測 `switchToFirstMessageMs` 約 `500.36ms`），但原腳本將 `resetClearedTimeline` 與 `authExpiryTriggeredLogin` 硬編碼為 `true`，未覆蓋 `401` 過期重登、`logout`、owner/guest 身分隔離、`telegram_scope` 切換與 9 會話 LRU 驅逐。

因此須透過 `spectra-ingest` 收斂計畫與規格：優先實作有證據的「工具抽屜退場與視口穩定鎖高」與「生命週期安全之記憶體預覽快取」，將無真機／量測依據的 P1 鍵盤時序改動與 P4 強制 `rAF` 排程予以 supersede／延期，並先修訂 `Task 1.1` 為真可見基線契約後再另派實作。

## What Changes

- **修訂 Task 1.1 為真可見基線與生命週期守門測試（不強制四項全 RED）**：
  - 依可觀察訊號重修 `scripts/mobile-ui-smoothness.test.py`：`keyboard` 座標扣減 `vv.offsetTop`（至少測 `offsetTop=0` 與 `334`）並區分模擬幾何通過與真機 iOS / OS 鍵盤 `unmeasurable` / `NOT_RUN`；`sheet` 移除 `dialog.open` / `867px` 誤判，改驗開啟期間高度連續性與非純屬性之可見退場動畫（可抓出 `sheet_attr_only` mutant）；`streaming` 改標 `hypothesis`，加入每幀 `bottomGapPx` 與 `scrollTop` 單調性（可抓出 `nofollow` mutant），修正實際發送 Hz 標稱並把未實測之長訊息 `parseMarkdown` 成本標為 `unmeasurable`；`revisit` 移除硬編碼 `true`，補齊 `reset` / `401` 過期重登 / `logout` / owner-vs-guest / `telegram_scope` / 9 會話 LRU / 零本地持久化（`localStorage`、`sessionStorage`、`IndexedDB`）守門測試（快取未實作前標為 `planned` / `not-exercised`）。
  - 腳本預設輸出改為每次執行獨立之 run-owned 臨時目錄（支援 `--out` 指定），每個 case 於 `finally` 落盤，交付須產出 `report.md` 與 `result.json`。
- **優先項目 1（P3）：Top-layer 工具抽屜退場與視口穩定鎖高**：
  - 保留 CSS `overlay` + `transition-behavior: allow-discrete` 漸進增強並以 `canTransitionDisplay()` 探測；不支援環境採 `:where(:not([data-closing]))` + `data-closing` + `getAnimations({ subtree: true })` 與短逾時保險，關閉前移除 `data-closing`，並於 `prefers-reduced-motion: reduce` 立即關閉不卡死。
  - 輸入框聚焦時點擊 `+`，先 `blur()` 並等 `visualViewport` 回穩高於鍵盤閾值後再鎖定並凍結 `--tools-height`（開啟期間高度不跳動），保留草稿、焦點返回 `+` 按鈕、歷史標記與 `Telegram BackButton` 契約。
- **優先項目 2（P2）：生命週期安全之記憶體有界會話預覽快取**：
  - 於 `useChatSocket` 實作僅存記憶體之有界 LRU 快照（上限 `8` 個會話，零 `localStorage`、`sessionStorage`、`IndexedDB` 持久化），快取鍵含 auth 世代 + `sessionId` + scope；排除 `isGuest` / `guestSnapshot`；於 `reset`、登出、`401` 過期、身分切換或 `telegram_scope` 變更時立即清除，並定義與權威 `sync` / 刪除訊息衝突之取代規則；可選搭配 `prefers-reduced-motion: no-preference` 單層 CSS `transform` 進場過渡（估計約 180ms）。
- **Supersede／延期 P1 與 P4 實作處方**：
  - Supersede P1「必須移除 `focusin` 立即加 `.ra-kb-open` 與 `focusout` `100ms` 延遲」處方，待真機證據後再議；保留安全區頂欄穩定、`vv.offsetTop` 可見幾何與缺省 `visualViewport` 退回 `100svh` 之回歸要求。
  - Supersede P4「必須將 `flushDelta` 改為 `requestAnimationFrame`」處方，改列延後；`ChatView` 移除冗餘 `smooth` `scrollIntoView` 改列可選（須量測支持或 PM 明確要求後才做）；保留手動上捲立即停止跟隨之回歸要求。

## Capabilities

### New Capabilities

- `mobile-ui-smoothness`: Mobile UI smoothness observable baseline contract, top-layer sheet exit and viewport-stabilized height locking, lifecycle-isolated bounded session timeline preview, and viewport/streaming regression guards

### Modified Capabilities

## Impact

- Affected specs: `mobile-ui-smoothness`
- Affected files (planned for subsequent jobs; zero product or test edits in this docs-only ingest):
  - Test harness: `scripts/mobile-ui-smoothness.test.py`
  - Planned product targets: `internal/static/index.html`, `internal/static/js/app.js`, `internal/static/js/chat/ComposerTools.js`, `internal/static/js/hooks/useChatSocket.js`, and optionally `internal/static/js/chat/ChatView.js`
  - Explicitly out of scope / untouched: `internal/static/js/chat/ChatHeader.js` (`#272` floating header), main `#287` Codex edits, Go backend (`internal/*.go`), HTTP/WebSocket payload schemas, and external dependencies, polyfills, cache frameworks, or Hub
