## 1. 修訂無頭行動端可觀察基線與生命週期守門測試（Task 1.1）

- [x] 1.1 依「真可見無頭基線與證據分類規範（修訂 Task 1.1）」重修 `scripts/mobile-ui-smoothness.test.py`，使四項測試改以可觀察幾何／狀態／生命週期契約判定（不要求四項全 RED），涵蓋：「Visual-viewport safe-area stability and fallback regression guard」（扣減 `vv.offsetTop` 且涵蓋 `offsetTop=0` 與 `334`、保留 `100svh` 降級、不將 `focusin` 先加 `.ra-kb-open` 判 RED、真機標 `unmeasurable`/`NOT_RUN`）、「Streaming manual-scroll disengagement and evidence-gated follow alignment」（標為 `hypothesis`、檢查每幀 `bottomGapPx <= 2px` 與 `scrollTop` 單調性以抓出 `nofollow` mutant、修正實際發送 Hz 標稱、未量測 `parseMarkdown` 成本標 `unmeasurable`）、`sheet`（原生退場有效 RED、移除 `dialog.open`/`867px` 誤判改驗開啟高度連續 `<= 1px`、驗證 fallback 可見過渡／清除 `data-closing`／焦點回 Plus 以抓出 `sheet_attr_only` mutant）與 `revisit`（保留有效 RED、移除硬編碼 `true`、補齊 `reset`/`401` 過期重登/`logout`/owner-vs-guest/`telegram_scope`/9 會話 LRU/零 `localStorage`+`sessionStorage`+`IndexedDB` 守門並將未有產品快取之分支標為 `planned`/`not-exercised`）；同時預設輸出至新 run-owned 臨時目錄、支援 `--out`、每 case 於 `finally` 落盤並產出 `report.md` 與 `result.json`（驗證目標：`python scripts/mobile-ui-smoothness.test.py --case all --out <run-dir>` 產出完整報告與可重現分類，且靈敏度探測確切抓出 `sheet_attr_only` 與 `nofollow` mutants）。

## 2. 工具抽屜退場過渡與視口穩定鎖高（優先項目 1）

- [x] 2.1 [after: 1.1] 實作 Top-layer sheet exit transition and viewport-stabilized height locking 與「Top-Layer 工具抽屜退場過渡與視口穩定鎖高（優先項目 1）」：於 `internal/static/index.html` 與 `internal/static/js/chat/ComposerTools.js` 實作 `overlay` + 獨立 `transition-behavior: allow-discrete` + `@starting-style` 原生退場及 `canTransitionDisplay()` 探測，不支援環境改採 `:is(.ra-composer-sheet[open]):where(:not([data-closing]))`、`data-closing`、`getAnimations({ subtree: true })` 與短逾時保險並在 `.close()` 前清除 `data-closing`（`prefers-reduced-motion: reduce` 且無動畫時立即關閉）；於輸入框聚焦點擊 `+` 時先 `blur()` 並等待 `visualViewport` 回穩高於鍵盤閾值後再鎖定並凍結 `--tools-height`（開啟期間高度變化 `<= 1px`），完整保留草稿、焦點還原至 `+`、歷史標記與 `Telegram BackButton` 契約（驗證目標：`python scripts/mobile-ui-smoothness.test.py --case sheet --out <run-dir>`、`python scripts/composer-attachment.test.py` 與 `python scripts/mobile-composer-mock.test.py` 全數通過）。

## 3. 生命週期安全之記憶體會話預覽快取（優先項目 2）

- [x] 3.1 [after: 1.1] 實作 Lifecycle-isolated bounded in-memory session timeline preview on revisit 與「生命週期隔離之記憶體有界會話預覽快取（優先項目 2）」：於 `internal/static/js/hooks/useChatSocket.js` 與 `internal/static/js/app.js` 建立僅存記憶體、上限 `8` 個會話之 LRU 預覽快取（零 `localStorage`、`sessionStorage`、`IndexedDB` 持久化），快取鍵含 `authGeneration + scope + sessionId`；完全排除 `isGuest`／`guestSnapshot`；於 `reset`、`clearWebSession` 登出、`401` 授權失效（`registerSessionExpiredHandler`）或 `telegram_scope` 變更時立即清除／遞增世代，並在 `sync` 不重疊、空結果、`tgScopeChanged` 或權威尾端視窗刪除舊訊息時以權威伺服器資料取代過期預覽；可選保留 `@media (prefers-reduced-motion: no-preference)` 單層 CSS `transform` 進場過渡（驗證目標：`python scripts/mobile-ui-smoothness.test.py --case revisit --out <run-dir>` 含全部生命週期守門測試 GREEN，且 `node scripts/telegram-chat.test.cjs` 通過）。

## 4. 延期決策回歸確認與全量前端驗證

- [x] 4.1 [after: 2.1, 3.1] 依「延期鍵盤時序改動與保留視口安全區回歸（Supersedes P1）」與「延期強制串流 rAF 排程並改列可選貼底（Supersedes P4）」執行完整前端回歸驗證（僅在量測支持或 PM 明示後才評估 `ChatView` 可選單行即時貼底，禁止擅改 P1 鍵盤 `focusin` 保護或強制 P4 `rAF` 排程），確認 `#272` `ChatHeader.js` 浮動頂欄、main `#287` Codex 與 Go 後端零更動、無新依賴或 polyfill（驗證目標：`python scripts/mobile-ui-smoothness.test.py --case all --out <run-dir>`、`python scripts/composer-attachment.test.py`、`python scripts/mobile-composer-mock.test.py`、`node scripts/console-usability.test.cjs`、`node scripts/telegram-chat.test.cjs` 與 `node scripts/frontend-layering.test.cjs` 全數通過）。

## 變更與 Supersedes 對照紀錄（非可執行任務）

以下為依 `#284` 證據與 `spectra-ingest` 調整後之舊文件任務對照紀錄；已取消／延期項目均未完成，故不標記為 `[x]`，亦不重解釋舊 CLI 索引（保留原 `pm-task-start-1` 所記 CLI `task_id=1` 起始紀錄，待基線重修後由 PM 核收）：

- **原 `1.1`**（建立無頭行動端流暢度基線與失敗測試（RED），對應 `pm-task-start-1` 紀錄）→ **收斂為新 `1.1`**：改為真可見訊號與誠實四象限分類，補齊生命週期守門與 `finally` 落盤，維持 pending 待另派修測。
- **原 `2.1`**（P1：移除 `focusout` 固定 `100ms` 延遲並改以閾值重寫 `.ra-kb-open` 時機）→ **Supersede／延期（未完成）**：對應 `design.md`「延期鍵盤時序改動與保留視口安全區回歸（Supersedes P1）」。無真機證據前保留 `index.html` 既有 `focusin` 保護；安全區 `offsetTop` 與 `100svh` 降級回歸併入 `1.1` 與 `4.1`。
- **原 `2.2`**（P2：會話快照快取與進場過渡）→ **重編為新 `3.1 [after: 1.1]`**：補充 auth 世代鍵、訪客隔離、`logout`/`401`/`reset`/`telegram_scope`/9 會話 LRU 與 `sync` 衝突取代規則，並依有證優先序排於 `2.1` 之後（兩者皆以 `[after: 1.1]` 獨立推進）。
- **原 `3.1`**（P3：工具抽屜退場與鍵盤協調）→ **提升並重編為新 `2.1 [after: 1.1]`**：解除對原 `2.1` 之依賴，新增 `--tools-height` 凍結（開啟中不跳高）與 `.close()` 前清除 `data-closing`。
- **原 `3.2`**（P4：`flushDelta` 強制 `rAF` 合幀與即時貼底）→ **Supersede／延期（未完成）**：對應 `design.md`「延期強制串流 rAF 排程並改列可選貼底（Supersedes P4）」。`rAF` 排程延期；`ChatView` 移除冗餘 `smooth` `scrollIntoView` 列為可選、須量測或 PM 明示後才改；手動上捲取消跟隨與 `bottomGapPx` 回歸併入 `1.1` 與 `4.1`。
- **原 `4.1`**（全量前端相容性、分層與回歸驗證）→ **更新依賴為新 `4.1 [after: 2.1, 3.1]`**。
