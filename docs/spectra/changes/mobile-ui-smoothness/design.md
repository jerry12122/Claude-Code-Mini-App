## Context

本設計依 `#284` 獨立審查（`D:/Temp/miniapp-kiro-review-20261201/mobile-review/{report.md,result.json,commands.txt}`）對受測分支 `feat/mobile-ui-smoothness`（`HEAD 88ac5006310d3b0b636dcbe80a6f2ae4d98400dc`）重跑與 mutant 探測之實證結果進行收斂，僅更新 Spectra 計畫文件，未改動任何產品或測試原始碼。技術約束維持 `CLAUDE.md` 瀏覽器支援矩陣（Chrome / Android WebView `111+`、Safari / iOS WKWebView `15.6+`、Firefox `121+`；無 npm bundler、無外部 polyfill，僅接受 `<= 20` 行無外部依賴自訂 fallback），並與 `#272` Telegram 浮動頂欄外觀及 main `#287` Codex 變更完全隔離。

## Goals / Non-Goals

**Goals:**
- 將 `Task 1.1`（`scripts/mobile-ui-smoothness.test.py`）收斂為依可觀察訊號判定的無頭基線與生命週期守門測試，正確分類 `pass` / `fail` / `unmeasurable` / `hypothesis`（不強制四項全 RED）。
- 優先實作有實測證據之兩項體驗修正：
  1. `ComposerTools` `<dialog>` 原生／`data-closing` 退場過渡，以及點擊 `+` 等待 `visualViewport` 回穩後鎖定並凍結 `--tools-height`。
  2. `useChatSocket` 生命週期隔離之記憶體有界 LRU（上限 `8`）會話預覽快取與權威 `sync` 衝突取代規則。
- 以正式 `Supersedes` 決策紀錄將缺乏真機／量測依據的 P1 鍵盤時序改動與 P4 強制 `rAF` 排程延期（標註未完成，非勾選完成），保留可觀察安全區與手動上捲回歸防護。

**Non-Goals:**
- 不引入任何外部 npm 依賴、polyfill（如 `@oddbird/popover-polyfill`）、大型快取框架、Hub 或後端 Go API／WebSocket payload 變更。
- 不更動 `internal/static/js/chat/ChatHeader.js` 與 `#272` 浮動膠囊頂欄外觀，亦不觸碰 main `#287` Codex 工作。
- 本輪（Spectra ingest）不執行產品修改、不重寫或回寫既有基線／review 原始證據（`D:/Temp/miniapp-mobile-smoothness-execution-20261201/baseline/` 與 `D:/Temp/miniapp-kiro-review-20261201/mobile-review/` 保持 immutable）。
- 在真機 iOS / OS 鍵盤證據或頁內 `>= 60Hz`（`>= 20k` 字）`parseMarkdown` 量測取得前，不對 `index.html` head viewport script 的 `focusin` 保護與 `useChatSocket` `flushDelta` 排程做盲目修改。

## Decisions

### 真可見無頭基線與證據分類規範（修訂 Task 1.1）
- **選擇**：修訂 `scripts/mobile-ui-smoothness.test.py` 使每個 case 皆以可觀察幾何、狀態與生命週期結果判定，而非以 DOM 屬性、CSS class 或呼叫次數作為唯一成功條件：
  - **執行與輸出衛生**：預設 `--out` 指向每次執行新建立的 run-owned 臨時目錄（避免覆寫既有證據），同時支援顯式 `--out <dir>`；每個 case 於 `finally` 獨立落盤 `baseline-<case>.json`，避免單一 case 逾時遺失整輪數據；最終交付必須產出 `report.md`、`result.json` 與 `baseline.json`。
  - **誠實標註不可量測指標**：真機 OS 鍵盤時序、`interactive-widget=resizes-content` 之 layout viewport 縮放、以及無法於當前外部驅動環境可靠取得的實際到達 Hz 與長訊息 `parseMarkdown` 耗時，一律標記 `unmeasurable` 或 `NOT_RUN`；絕不以錄影 VFR/FPS（`59.48fps`）充當 render FPS 或 INP。
  - **`keyboard` 契約**：可見座標須扣減 `vv.offsetTop`（`headerRect.top - vv.offsetTop`、`composerRect.bottom - vv.offsetTop`），至少測試 `offsetTop = 0` 與 `334` 兩種模擬狀態，並保留 `window.visualViewport` 缺省時退回 `100svh` 無報錯之驗證；不再把 `focusin` 先加 `.ra-kb-open` 或 `focusout` class 旗標單獨判為 RED。無頭模擬分類為「可見幾何 pass / iOS 與真機 unmeasurable (`NOT_RUN`)」。
  - **`sheet` 契約**：保留原生退場有效 RED（關閉即 `display: none`、`animations: []`）；移除原 `dialog.open` / `867px` 誤判（實測 `867 = 510 + 357` 為 `ra-tools-slide-up` 進場起始幀），改驗點擊 `+` 時先 `blur` 輸入框、等待 `vv` 穩定後鎖定高度且開啟／還原期間 `rect.height` 變化 `<= 1px`（目標閾值；對比 `#284` 實測 `--tools-height` 由 `357px` 跳升至 `590.8px`、抽屜高 `357px -> 452.2px`）；fallback 退場必須驗證關閉後動畫視窗內 dialog 仍可見且 `opacity` 或 `transform` 有變化、完成後才關閉且 `data-closing` 已清除、焦點回到 Plus，`prefers-reduced-motion: reduce` 下無阻擋關閉（實測目標可明確抓出 `sheet_attr_only` mutant）。
  - **`streaming` 契約**：改標 `hypothesis`（無可見缺陷實證，對比 `#284` `probe_frames` 實測原版與瞬間貼底／不跟隨 mutant 的 `maxFrameGap` 皆為 `28px`）；必須量測每幀 `bottomGapPx <= 2px` 與 `scrollTop` 單調性（可抓出 `nofollow` mutant），並回報實際達成的發送頻率（原標稱 `20Hz / 60Hz` 實測約 `16.1Hz / 32.3Hz`），保留手動上捲立即停止跟隨（`scrollUpDisengage`）檢查；`parseMarkdown` 次數與累積 ms 未實測前標為 `unmeasurable`。
  - **`revisit` 契約**：保留「切換回訪出現載入提示且無快取預覽」為有效 RED（注意 mock 注入之 `450ms` 延遲造成之 `500.36ms` 僅為測試夾具延遲，不作為真實本機 sync 延遲大小，僅以 `previewVisibleBeforeSync` 布林值與生命週期結果為準）；移除硬編碼為 `true` 之假欄位，於產品快取實作前先加入生命週期守門測試：`reset` -> 再開 `s-1`、`401` 過期 -> 重登 -> 再開 `s-1`、`logout` -> 重登 -> 再開 `s-1`、owner vs `guest`／`guestSnapshot` 隔離、`telegram_scope` 切換、`9` 個會話 LRU 驅逐，以及同時檢查 `localStorage`、`sessionStorage` 與 `IndexedDB` 皆無聊天資料持久化；尚未有產品快取而無法觸發預覽命中的測試分支須誠實標註 `planned` / `not-exercised`。
- **替代方案**：沿用原「四項皆強行判 RED」或僅看屬性與函式呼叫次數（已被 `#284` `sheet_attr_only` 與 `nofollow` mutant 證明無效，故淘汰）。

### Top-Layer 工具抽屜退場過渡與視口穩定鎖高（優先項目 1）
- **選擇**：依據 `modern-web-guidance` 之 `animate-to-from-top-layer` 指引與 `CLAUDE.md` 政策實作：
  - **退場偵測與 CSS 契約**：在 `internal/static/index.html` 保留 `overlay` 與獨立 `transition-behavior: allow-discrete`（禁止寫進 `transition` 簡寫以免舊版瀏覽器整條忽略）及 `@starting-style` 進場；於 `internal/static/js/chat/ComposerTools.js` 以 `CSS.supports('overlay', 'auto')` 搭配 `canTransitionDisplay()` 延遲探測（避免 Firefox 解析 `allow-discrete` 卻不實際過渡 `display` 之已知行為）判斷原生支援。
  - **非原生 Fallback（`data-closing`）**：CSS 以 `:is(.ra-composer-sheet[open]):where(:not([data-closing]))` 包覆開啟態與 `@starting-style`；關閉流程於 `close()` 與 `cancel` 事件路由共用同一 helper：設 `data-closing`，等待 `element.getAnimations({ subtree: true })` 的 `finished` Promise 與保險逾時競速，**務必於呼叫 `dialog.close()` 前移除 `data-closing`**，避免關閉後殘留屬性；若 `prefers-reduced-motion: reduce` 生效且 `getAnimations()` 為空，立即執行 `dialog.close()` 並將焦點還給 `plusRef`。
  - **點擊 `+` 視口回穩後鎖高與凍結**：在 `ComposerTools` 點擊 `+` 時若輸入框正聚焦，先主動 `blur()`，等待 `window.visualViewport` 回穩高於鍵盤閾值（附短保險逾時，估計 `<= 350ms` 上限，實際值由 `sheet` 測試確認）後才呼叫 `showModal()` 並計算鎖定 `--tools-height`；開啟與關閉動畫期間凍結該高度不再隨 `vv` 餘波重算，確保開啟期間 `rect.height` 變化 `<= 1px`，同時完整保留草稿內容、瀏覽器 `popstate` 歷史標記與 `Telegram BackButton` 契約。
- **替代方案**：CSS Anchor Positioning（Safari 15.6–26 與 Chrome 111–156 不支援，且專案禁止 polyfill）或以屬性計時固定等待（不具 `getAnimations()` 可靠性且易與系統動畫設定衝突，故不採用）。

### 生命週期隔離之記憶體有界會話預覽快取（優先項目 2）
- **選擇**：於 `internal/static/js/hooks/useChatSocket.js` 與 `internal/static/js/app.js` 實作無外部套件、零本地落地之記憶體快取：
  - **有界 LRU 與鍵設計**：模組層 `Map` 維護上限 `8` 個會話之 LRU（超過第 9 個時驅逐最舊項目），嚴禁寫入 `localStorage`、`sessionStorage` 或 `IndexedDB`。快取鍵必須組合 `authGeneration + ':' + (tgScopeKey || 'web') + ':' + sessionId`，確保同 `sessionId` 在不同登入世代或不同 Telegram 帳號／對象間絕不碰撞。
  - **Auth 世代與全域清除匯流**：於 `app.js` 透過 `registerSessionExpiredHandler` 與 `authed` 狀態切換點（涵蓋 `clearWebSession` 主動登出、`401` 過期 `handleUnauthorized`、以及 Telegram `ensureTelegramSession` 401/403）遞增 `authGeneration` 並呼叫 `clearSessionTimelineCache()` 立即清空所有預覽；`useChatSocket` 收到 `reset` 事件時亦立即清除該會話快取。
  - **訪客／分享快照排除**：`isGuest`、`isGuestMode` 與 `guestSnapshot` 路徑完全繞過快取（不讀取亦不寫入）。
  - **預覽與權威伺服器衝突／刪除訊息取代規則**：命中預覽時僅於主訊息清單呈現並分離同步中狀態；當後續權威 `sync` 或 HTTP 回應抵達時，若發生 `tgScopeChanged`、新舊訊息視窗無交集（`!overlaps`）、`sync` 回傳空訊息、或權威 `sync` 尾段視窗已不包含預覽中的尾端訊息（代表訊息遭刪除或覆寫），一律以權威伺服器資料取代該快取與畫面尾端訊息（不得保留未在最新權威視窗內的過期尾端列），並同步更新或移除對應 LRU 條目。
  - **可選進場過渡**：於 `@media (prefers-reduced-motion: no-preference)` 提供純 CSS `transform` 進場過渡（估計 `180ms`，由實際視覺檢視與 `reduced-motion` 契約確認）。
- **替代方案**：使用 `sessionId` 單鍵或持久化至 IndexedDB（無法防範同裝置換帳號／過期重登殘留與違反 TG 不落地規格，故排除）。

### 延期鍵盤時序改動與保留視口安全區回歸（Supersedes P1）
**Supersedes**: mobile-ui-smoothness / Visual Viewport 雙向閾值合幀與移除 focusout 固定延遲
- **選擇**：正式 supersede 原 P1「必須移除 `focusin` 立即加 `.ra-kb-open` 與 `focusout` `100ms` 固定延遲」處方，實作改動**延期（未完成）**。`#284` 審查指出 `index.html` head viewport script 於 `focusin` 先加 `.ra-kb-open` 是為了防止 iOS 在鍵盤彈出前把整頁與頂欄捲出安全區；無頭模擬下可見幾何已通過（`headerDeltaPx=0`、`bottomGapPx=0`，且 `offsetTop=334` 探測扣減後 `visualTop=0`），在取得真機 iOS / Android OS 鍵盤證據前不得破壞該保護。
- **保留之回歸要求**：`scripts/mobile-ui-smoothness.test.py` 持續回歸檢查扣減 `vv.offsetTop` 後（`offsetTop=0` 與 `334`）安全區頂欄誤差 `<= 2px`、無底部空隙，以及 `window.visualViewport` 缺省時安全退回 `100svh`。

### 延期強制串流 rAF 排程並改列可選貼底（Supersedes P4）
**Supersedes**: mobile-ui-smoothness / 串流 Delta rAF 合幀與貼底即時對齊
- **選擇**：正式 supersede 原 P4「必須將 `useChatSocket` `flushDelta` 改為 `requestAnimationFrame`」處方，實作改動**延期（未完成）**。`#284` 審查證實原基準未達 60Hz burst（實測僅 ~16.1Hz / ~32.3Hz）、未量測長訊息 `parseMarkdown` 次數與耗時、headless 幀時間抖動大（曾出現 `33.3ms`–`150.2ms` 幀與 `68ms` longtask），且 `VirtualMessages` layout effect 已在繪製前執行 `scroll.scrollTop = scroll.scrollHeight` 貼底；盲目改為每幀 `rAF` 可能增加解析負載。
- **可選項目與保留回歸**：`ChatView` 自動跟隨期間移除冗餘 `smooth` `scrollIntoView` 列為**可選（僅於量測支持或 PM 明確要求後才改）**；若未來重啟 P4 評估，須先於頁內 timer 產生真 `>= 60Hz` burst 並以 `>= 20k` 字訊息實測 `parseMarkdown` 次數與累積耗時。保留使用者手動上捲立即取消跟隨與 `bottomGapPx <= 2px` 可見跟隨回歸驗證。

## Implementation Contract

- **Behavior**:
  1. `Task 1.1` 修訂後之 `scripts/mobile-ui-smoothness.test.py` 依可觀察訊號誠實分類：`keyboard` 模擬可見幾何（含 `offsetTop=0` 與 `334`）與 `100svh` 降級；`revisit` 無快取 RED 與全生命週期守門測試；`sheet` 原生退場 RED、可見 fallback 退場及視口穩定後鎖高；`streaming` 標為 `hypothesis`、檢查 `bottomGapPx <= 2px`、實際 Hz 與手動上捲停止跟隨。
  2. 優先項目 1（`ComposerTools`）關閉時執行原生 `overlay` 或 fallback `data-closing` 可見退場過渡，關閉後無殘留 `data-closing` 且焦點返回 Plus；輸入框聚焦點 `+` 時先 `blur()`、等 `vv` 穩定再鎖定並凍結 `--tools-height`，保持草稿與既有 `Telegram BackButton`／歷史契約。
  3. 優先項目 2（`useChatSocket` + `app.js`）以 auth 世代 + `sessionId` + scope 為鍵之記憶體 LRU（上限 `8`）提供已訪會話瞬時預覽，完全隔離 `isGuest`/`guestSnapshot`，於 `reset`/登出/`401` 過期/`telegram_scope` 變更時立即清除，並由權威 `sync` 取代過期或已刪尾端訊息。
- **Interface / Data Shape**:
  - CSS 狀態與自訂屬性：`html.ra-kb-open`、`--ra-vvh`、`--ra-vvt`（既有 head viewport script 維持不變）；`.ra-composer-sheet` 具 `overlay` + `transition-behavior: allow-discrete` 與 `:is(.ra-composer-sheet[open]):where(:not([data-closing]))`、`--tools-height`（開啟期間凍結）。
  - 快取模組介面：`useChatSocket` 內部之 LRU `Map`（鍵 `${authGen}:${tgScopeKey || 'web'}:${sessionId}`，上限 `8`）與匯出清理／世代推進函式 `clearSessionTimelineCache(sessionId?)` 及 `bumpSessionCacheAuthGen()`，供 `app.js`（`registerSessionExpiredHandler` 與 `authed` 轉換）與 `useChatSocket` `reset` 呼叫。
  - 基線腳本介面：`python scripts/mobile-ui-smoothness.test.py --case <keyboard|revisit|sheet|streaming|all> [--out <dir>]`；未傳 `--out` 時建立 run-owned 臨時目錄；每 case 於 `finally` 輸出 `baseline-<case>.json`，完整執行輸出 `baseline.json`、`report.md`、`result.json`，含 `classification`、`unmeasurable` / `NOT_RUN` 及 `planned` / `not-exercised` 標記。
  - 零後端 HTTP/WebSocket payload 格式變更、零新套件或 Hub。
- **Failure Modes**:
  - `window.visualViewport` 缺省或數值異常時退回 `100svh`，不拋出 `pageerror`。
  - `getAnimations()` 不可用、回傳空陣列（含 `prefers-reduced-motion: reduce`）或逾時時，`ComposerTools` 退場 helper 清除 `data-closing` 並執行 `dialog.close()`，絕不卡死。
  - `visualViewport` 於點 `+` 後未於安全逾時內穩定時，改以當前穩定視口鎖定 `--tools-height` 並凍結開啟高度，不阻斷開窗。
  - `revisit` 快取遇 `reset`、登出、`401` 過期、`guest`/`guestSnapshot`、`telegram_scope` 不符、非重疊 `sync` 或尾端刪除衝突時立即清空或以權威清單取代，不殘留跨帳號／過期內容。
  - 測試腳本單一 case 失敗或逾時時於 `finally` 寫出該 case 結果並關閉自有 HTTP/Playwright 資源，不影響其他 case 結果落盤。
- **Acceptance Criteria**:
  1. **Task 1.1 修訂驗收**：於無頭 Playwright `390x844` `has_touch=True` 執行 `scripts/mobile-ui-smoothness.test.py --case all --out <run-dir>` 產出完整 `baseline.json`、`report.md`、`result.json`；mutants 敏感度驗證可確切抓出 `sheet_attr_only`（必須 fail）與 `nofollow`（必須 fail）；`revisit` 生命週期守門無硬編碼 `true` 且未實作快取欄位標註 `planned` / `not-exercised`。
  2. **優先項目 1 & 2 實作驗收**：實作後 `sheet` 與 `revisit`（含全部生命週期守門情境）轉 GREEN；`keyboard` 模擬幾何維持 `<= 2px`（扣 `offsetTop`）且無底部空隙；`streaming` 維持手動上捲停止跟隨與 `bottomGapPx <= 2px`。
  3. **既有測試全數通過**：`scripts/mobile-composer-mock.test.py`、`scripts/composer-attachment.test.py`、`node scripts/console-usability.test.cjs`、`node scripts/telegram-chat.test.cjs`、`node scripts/frontend-layering.test.cjs`。
- **Scope Boundaries**:
  - **In Scope（後續實作階段）**：`scripts/mobile-ui-smoothness.test.py`、`internal/static/index.html`、`internal/static/js/app.js`、`internal/static/js/chat/ComposerTools.js`、`internal/static/js/hooks/useChatSocket.js`（以及僅在顯式授權或量測支持時才修改的 `internal/static/js/chat/ChatView.js`）。
  - **Out of Scope**：`internal/static/js/chat/ChatHeader.js` 與 `#272` 浮動頂欄、main `#287` Codex 變更、Go 後端 `internal/*.go`、`internal/static/js/core/core.js` API 協議、任何新 npm 依賴／polyfill／外部快取框架／Hub、以及在無真機／頁內量測證據前擅自變更 P1 鍵盤時序或強制 P4 `rAF`。
  - **當前狀態說明**：本輪 `spectra-ingest` 僅完成計畫文件收斂與一致性驗證，未進入實作或測試修改；Task 1.1 修訂與後續實作將由 PM 另行派工執行。

## Risks / Trade-offs

- **[Risk] 凍結開啟期間 `--tools-height` 可能在極端多階段鍵盤動畫時短暫留用較保守高度** → **Mitigation**: 點擊 `+` 時先等 `visualViewport` 回穩高於鍵盤閾值（附安全逾時）才鎖定，若未超時則以還原後視口鎖定，兼顧不跳高與足夠可視高度。
- **[Risk] 單頁不整頁重整下的 `401` 過期重登或切換使用者可能重用同 `sessionId`** → **Mitigation**: 快取鍵納入單調遞增 `authGeneration` 並於 `registerSessionExpiredHandler` 與 `authed` 狀態切換清空整份 `Map`，搭配 `Task 1.1` 重登守門測試驗證。
- **[Risk] 真機 iOS WKWebView 軟鍵盤行為與無頭 mock `visualViewport` 仍有落差** → **Mitigation**: 保留既有 `focusin` 防捲動保護並將真機鍵盤明確標註為 `NOT_RUN` / `unmeasurable`，待真機測試後再決定是否需要後續獨立變更。

## Open Questions

1. **工具抽屜主頁是否免設 `Telegram BackButton`**：保留為待使用者確認項目；現行契約仍要求工具主頁顯示 `BackButton`（受 `mobile-composer-sheet` 規格與 `scripts/composer-attachment.test.py` 約束）。
2. **真機 iOS 鍵盤與長串流（`>= 20k` 字、真 `>= 60Hz` burst）量測**：於本無頭套件外另行規劃真機或頁內壓測確認，作為日後是否重啟 P1／P4 的前置依據。
