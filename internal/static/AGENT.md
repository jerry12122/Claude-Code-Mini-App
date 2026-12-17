# `internal/static/` 前端開發指南

本目錄從單一 3500 行 `index.html` 拆成 `index.html` + `js/` 下依職責分資料夾的多個檔案（core / hooks / session / chat / ui）。這裡是純瀏覽器 no-build React，**沒有任何編譯步驟**，行為跟一般 npm 專案不同，動手改之前先看完 TL;DR。

## TL;DR

1. **沒有建置步驟**：伺服器（`bundle.go`，esbuild Go API）依 `index.html` 的本地 `<script src="./js/...">` 順序逐檔轉譯 JSX 並串接成記憶體中的 `js/app.bundle.js`，回給瀏覽器的 `index.html` 已把這些標籤合併成一個、並移除 Babel。沒有 webpack/vite/npm。改完存檔、重新整理即可（開發建置會偵測檔案變動重編；production 啟動時編譯一次）。檔案仍是全域 script，不可使用 `import`／`export`。
2. **`<script>` 的順序即依賴順序**：各檔 top-level 的 `function`/`const`/`let` 共用同一個全域作用域，前面的檔案定義、後面的檔案才能用。順序錯了會直接 `ReferenceError`。資料夾只是分類，**不影響**共用作用域——載入順序完全由 `index.html` 裡 `<script>` 標籤的排列決定，跟檔案實際放在哪個資料夾無關。
3. `js/app.js` **必須排最後**——它含 `ReactDOM.createRoot(...).render(<App/>)`，且依賴前面所有檔案定義好的元件。
4. 任何 `<script>` **都不能加 `async`**，否則載入順序不保證，會打破上面的共用作用域假設。
5. 沒有模組系統：**不要寫 `import`/`export`**，新增的東西直接宣告在全域即可被其他檔案用。
6. 開發模式（未加 `-tags production` 的建置，例如 `go run ./cmd/desktop`、`go run ./cmd/server`）直接從磁碟提供 `internal/static/`，改完 `.js` 重新整理即可。**production 建置（`-tags production`，即發佈的桌面 EXE）會把 `index.html`、`favicon.ico`、`js/` 嵌入執行檔**，改前端後必須重新建置才會生效（見下方「資源來源」）。
7. **Tailwind 是預先編譯的靜態 CSS**：`js/vendor/tailwind.css` 由 `python scripts/build-css.py` 產生並提交。新增或改了 `className` 後要重跑它（CI 的 `--check` 會擋下過期）；開發時設 `CMA_TAILWIND_JIT=1` 啟動伺服器可改回即時編譯（Play CDN），不必每次重產。

## 檔案地圖

`index.html` 現在只剩 `<head>`（CDN script 標籤、Babel 註冊、`<style>`）+ `<div id="root">` + 依序載入的 `<script type="text/babel" data-presets="react-classic" src="./js/xxx.js">`。實際載入順序（見 `index.html` 底部）：

| # | 檔案 | 內容 |
|---|------|------|
| 1 | `js/core/core.js` | 第一行 `const { useState, ... } = React;`（全域 hook 別名，所有元件都靠這行）。Telegram WebApp 初始化、localStorage 偏好、API base 推算（`resolveApiUrl`）、session 過期/401 處理、`wsURL`、`parseMarkdown`、基礎 hooks（`useMediaQuery`）、label 工具。 |
| 2 | `js/ui/uiAtoms.js` | 小型展示元件：`SessionStateChip`、各種 Badge/Chip、`PermMode`/`Model`/`Effort` Select、`QuotaBadge`、`ShellOutput`、`InputModeTab`、`ModeToggleBtn`、`MessageCopyButton` 等 41 個 UI 原子。原本同檔的非 UI 工具已依 `docs/spec/frontend-architecture.md` 第 2 節拆出（見 1a 至 1f）。 |
| 1a | `js/core/toast.js` | `showToast`／`copyText`／`hapticTap` 等純 DOM 工具。放 `core/` 而非 `ui/` 是因為 `hooks/composerDrafts.js` 需要它，留在 `ui/` 會形成 hooks → ui 的反向依賴。 |
| 1b | `js/hooks/composerDrafts.js` | 草稿與待送輸入的持久化、每個 session 的輸入模式。 |
| 1c | `js/hooks/cliArgs.js` | 自訂 CLI 引數解析與 `--model` 取出／合併。 |
| 1d | `js/hooks/messageRows.js` | `mapMessageRow` 與 SQLite datetime 解析／時間格式。 |
| 1e | `js/hooks/quotaMetrics.js` | quota 版型表與數值計算（顏色函式留在 `ui/uiAtoms.js`）。 |
| 1f | `js/hooks/forwardPrompt.js` | 轉送、第一則訊息的短命 WS 送出（連線擁有者）、接手草稿。 |
| 2a | `js/ui/SessionTabs.js` | 桌面版（≥1024px）會話分頁：`SessionTabBar`（分頁列：名稱、agent 圖示、狀態點、關閉鈕、中鍵關閉、分頁拖曳與放置插入指示線）與 `SessionGroupFrame`（群組外框：分頁列 + 內容區，內容區拖放預覽覆蓋層）。依賴 `tabGroups.js` 的拖放純函式，載入於 `SplitLayout.js` 之後。 |
| 2b | `js/hooks/tabGroups.js` | 分頁群組的純邏輯（無 React 依賴）：`tabGroupsReducer`（`open`/`close`/`move`/`splitDrop`/`focus`/`setRatio`/`setOrientation`/`toggleSplit`/`prune`/`clear`）、持久化與舊鍵 `miniapp_split_chat_state` 遷移（`miniapp_tab_groups_v1`）、拖放輔助（`calculateDropRegion`、`calculateTabInsertIndex`、`resolveDropAction`）與快捷鍵對應 `resolveTabShortcut`。測試：`scripts/tab-groups.test.cjs`（`node --test scripts/*.test.cjs`，以 `vm` 載入此檔）。 |
| 2f | `js/hooks/telegramTimeline.js` | Telegram 時間線合併的純函式（無 React 依賴）：`tgMergeList`／`tgUpsert`（依穩定識別 account:peer:message_id 或本機 ID 合併，待傳以 `replaces_client_message_id` 取代）、`tgApplyDelivery`、`tgApplySync`（只併入最新有界頁、改綁時丟棄舊 scope）。必須在 `useChatSocket.js` 之前載入。測試：`scripts/telegram-chat.test.cjs`。 |
| 3 | `js/hooks/useChatSocket.js` | `ChatView` 的 WebSocket 連線/重連、串流解析、訊息與設定狀態，抽出 `{ messages, state, send, flushPendingModes, ... }`。 |
| 4 | `js/hooks/useNewSessionForm.js` | `SessionView` 建立表單與 `ForwardModal` 新建會話共用的表單狀態＋payload 組裝邏輯。 |
| 5 | `js/chat/ForwardModal.js` | `ForwardModal` 元件。 |
| 6 | `js/session/SessionView.js` | `SessionView`（session 列表畫面）。 |
| 7 | `js/chat/ChatHeader.js` | `SlashCommandMenu` + `ChatSessionHeader`。 |
| 8 | `js/chat/MentionMenu.js` | `@mention` 選單、上方 chips、送出時 `[miniapp]` 展開（詢問／討論，不是 Forward）。 |
| 9 | `js/chat/MessageActions.js` | 訊息長按：`useLongPress`、浮動小選單 `MessageContextMenu`（複製／轉發，樣式參考 Claude iOS）、容器 `MessageActionsHost`。觸控裝置上 `.msg-lp` 會關閉原生選字，由此接手。 |
| 9a | `js/chat/ComposerTools.js` | 手機 Plus、原生工具 dialog、設定單選頁與返回／焦點生命週期；桌面沿用內嵌工具。 |
| 10 | `js/chat/ChatView.js` | `ChatView`（聊天主畫面，render + 操作 handler；WS 邏輯已移至 `useChatSocket`）。 |
| 2c | `js/ui/desktopUpdate.js` | 桌面更新的純函式（狀態文字、錯誤代碼對應文字、`busyReason` 說明）與 `window.__desktopUpdater` 橋接；非桌面環境不掛載。測試：`scripts/desktop-update.test.cjs`。 |
| 2d | `js/ui/DesktopUpdateSection.js` | 設定與系統匣共用的「桌面更新」區塊：版本／SHA、可用版本、純文字更新內容（不執行 HTML）、進度、下載、稍後、重新啟動並更新、重試。 |
| 2e | `js/hooks/useDesktopUpdate.js` | 訂閱 `desktop-update-state` 事件的 hook，回傳最新快照與 `request(action)`；只送出 check／download／restart／status。 |
| 2g | `js/ui/SettingsParts.js` | 設定頁共用零件：分類圖示 `SettingsIcon`、`SettingsGroup`、`SettingRow`、`SettingBadge`、開關 `SettingSwitch`（原生 checkbox 加 `role="switch"`）與分類分組 `settingsNavGroups`。樣式是 `index.html` 的 `.ra-set-*`／`.ra-switch`／`.ra-btn`。必須在 `js/ui/SettingsModal.js` 之前載入。 |

（以上三列為桌面更新新增，依 `index.html` 實際順序登記於表中對應位置附近；它們只在 JSX render 時使用，但必須在 `js/app.js` 之前載入。）
| 11 | `js/app.js` | `PasswordView`、`DebugBanner`、`App`，以及 `ReactDOM.createRoot(document.getElementById('root')).render(<App />)`。**必須最後載入**。 |

後端：`internal/server/server.go` 透過 `static.Assets`（見下方「資源來源」）提供前端。非 production 建置讀磁碟，因此：
- 新增/修改 `js/*.js` 立刻生效，不用重啟、不用重編譯 Go binary。
- production 建置的前端是編譯時嵌入的，改 `js/*.js` 後要重新 `go build -tags production`。

## 跨檔共用作用域的原理

`@babel/standalone` 對每個 `type="text/babel"` 的 `<script>` 做轉譯後，是透過「注入一個沒有 `type` 屬性的 classic `<script>`」來執行轉譯結果的。這意味著：

- 每個檔案 top-level 宣告的 `function`、`const`、`let` 會進入**同一個全域詞法環境**，不是各自獨立的模組作用域。
- A 檔定義的東西，B 檔可以直接用——**前提是 A 的 `<script>` 標籤排在 B 前面**，因為 script 是依序注入、依序執行的。
- 一旦某個 `<script>` 加了 `async`，瀏覽器不保證依原順序執行，會打破「前面先定義」的假設，導致間歇性的 `ReferenceError`。**所以每個 script 標籤都不能加 `async`**（目前也確實都沒有）。

有一個重要的例外：**元件互相參照（發生在 render body / JSX 裡）不受定義先後影響**，因為所有 JSX 只有在 `App` 被 `render()` 呼叫、實際渲染時才會執行，那時所有檔案早已全部載入完畢。例如 `chat/ChatView.js`（第 9 個）裡的 JSX 可以引用 `app.js`（第 10 個）定義的東西也不會報錯，只要不是在 `ChatView.js` 的 top-level 直接執行。

真正需要在意順序的，是**檔案載入時就會立即執行的 top-level 程式碼**（例如 `core.js` 開頭那行 `const { useState, ... } = React` 的解構賦值、模組層級的初始化邏輯、`window.Telegram?.WebApp` 檢查等）。這類程式碼依賴的東西，必須在更前面的檔案已經定義好。

每個 `<script>` 標籤都帶 `data-presets="react-classic"`，代表**各檔案是獨立轉譯的**，Babel 不會把所有檔案合併成一份再轉譯——所以型別/語法錯誤只會出現在對應的那個檔案裡，但共用作用域仍然成立（轉譯是獨立的，執行時的全域環境是共用的）。

## 新增或修改元件的步驟

**修改既有元件**：直接找到對應檔案（依上面檔案地圖）編輯，存檔後重新整理瀏覽器。不用管順序，因為檔案本身沒動。

**新增元件時**：
1. 決定新元件屬於哪個既有檔案，或是否要開新檔。
2. 若開新檔：
   - 決定它依賴誰（用了哪些其他檔案定義的東西），把新 `<script>` 標籤插在**所有它依賴的檔案之後**。
   - 若它會被其他既有檔案在 top-level 直接呼叫/使用（少見），則要排在那些檔案**之前**；若只是被 JSX render body 參照，順序不重要（只要不排在 `app.js` 之後，因為 `app.js` 必須是最後一個）。
   - 在 `index.html` 裡插入 `<script type="text/babel" data-presets="react-classic" src="./js/<資料夾>/新檔名.js"></script>`，**不要加 `async`**。
   - `js/app.js` 永遠是最後一個 `<script>`，新檔案一律插在它前面。
3. 若加在既有檔案裡，遵照該檔案現有的匯出風格（直接宣告全域 `function`/`const`，不用 `export`）。
4. 全程不要寫 `import`/`export`——這是全域 script，不是 ES module。

## 驗證方式

- **一般開發**：改完直接重新整理瀏覽器，no-build，不需要任何編譯指令。
- **語法檢查（可選，建議大改/切檔後執行）**：因為沒有編譯期把關，`@babel/standalone` 的轉譯錯誤只會在瀏覽器 console 裡以 runtime 錯誤出現。若要在改動後快速確認每個檔案語法正確，可寫一個小 Node 腳本，用 `@babel/standalone`（或 `@babel/core` + `@babel/preset-react`）對 `js/*.js` 逐一跑 `Babel.transform(source, { presets: ['react'] })`，任何拋出的 SyntaxError 即代表該檔案有問題。這不是專案既有的自動化流程，只是建議的手動排查手段。

## 資源來源：production 嵌入與開發磁碟

- `assets_production.go`（`//go:build production`）以 `go:embed index.html favicon.ico js` 嵌入；`assets_dev.go`（非 production）以 `os.DirFS("internal/static")` 讀磁碟。兩者都提供 `Assets fs.FS`，伺服器首頁、`ShareHandler.Page`（分享頁）與桌面 favicon 都從這同一個來源讀取。
- **production**（`go build -tags production`，即發佈的桌面 EXE）只包含 `index.html`、`favicon.ico` 與 `js/`。不包含 `AGENT.md`、Go 原始碼、`uploads/` 或文件；磁碟上殘留的舊 `internal/static/` 不會遮蔽嵌入資源。
- **開發**（未加 tag）直接讀磁碟，改完 JS 重新整理即可。`go run ./cmd/desktop` 屬於此模式。
- **`/uploads/<檔名>`** 永遠由 `static.Uploads`（磁碟 `internal/static/uploads/`）提供。這是使用者資料（例如聊天截圖），不被嵌入，桌面更新也不會動它。
- 測試：`go test ./internal/static`（開發模式）與 `go test -tags production ./internal/static`；桌面更新的純函式測試為 `node --test scripts/desktop-update.test.cjs`。

## 備份與還原

- 拆分前的原始單檔備份於 repo 根目錄：`backups/index.html.20260805.bak`。
- 若拆分後的多檔版本出問題需要緊急還原，可將該備份檔內容複製回 `internal/static/index.html`，並移除/忽略 `internal/static/js/` 目錄（`app.Static` 只會依 `index.html` 裡宣告的 `<script src>` 載入檔案，不會自動抓目錄下所有檔案）。
