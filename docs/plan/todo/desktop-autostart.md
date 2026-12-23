# 桌面版開機自動啟動：需求、現況與做法

狀態：規劃中，main 上完全沒有。這是獨立功能，和任務模式（`docs/plan/todo/task-mode.md`）無關，不要混在同一支 PR。

> **這份文件夠開工。** 目標在第 1 節，現況在第 2 節，建議做法在第 3 節，驗收在第 4 節。
> 細節由實作者自己判斷（第 5 節），只有和第 1 節的目標衝突時才問使用者。

## 1. 使用者的需求（2026-12-23）

使用者原話：「開機自啟」、「開機自啟 獨立功能 不要混為一談」。

整理成目標：

- 開機（Windows 登入）後 MiniApp 自己跑起來，不用手動點捷徑，Telegram 和網頁就能直接連。
- 做成一個獨立功能，單獨一支 PR。

以下是這份文件替使用者先定的預設（理由見第 3 節），不是使用者講的：

- 只做 Windows 桌面版（`cmd/desktop`），預設關，使用者自己打開。
- 開機啟動時不跳視窗，直接縮在系統匣。

## 2. main 上目前有的（2026-12-23，main = `8e6acce`）

**開機啟動：完全沒有。** 程式、安裝程式、文件都查不到登錄檔 `Run`、工作排程器、啟動資料夾的任何寫入。

### 桌面版 `cmd/desktop/main_windows.go`

- 同一個行程裡跑伺服器（`server.Start`）和 Wails v3 視窗（`go.mod`：`wails/v3 v3.0.0-beta.26`），有系統匣圖示（開啟視窗／檢查更新／匯出輸入法診斷／結束）。
- 關視窗只會縮到系統匣（`WindowClosing` hook 裡 `window.Hide()` 加 `e.Cancel()`），要從系統匣「結束」或 Ctrl+Q 才會真的關。
- **沒有任何命令列參數**：視窗一律在啟動時顯示，沒有「啟動時直接縮在系統匣」的選項。
- 單一實例：`SingleInstance.UniqueID = "com.jerry12122.claude-miniapp"`，第二次啟動只會叫出第一個的視窗（`OnSecondInstanceLaunch` → `show()`），所以重複啟動不會開兩個伺服器。
- `main()` 第一行是 `updater.HandleHelperMode()`（Wails 自我更新的 helper 模式），註解寫明在它之前不得做任何事。
- 工作目錄（`chdirToExeIfConfigured` → `install_windows.go` 的 `setDesktopWorkDir`）：
  - **安裝版**（exe 旁有 `installed.flag`）：一律切到 `%LOCALAPPDATA%\ClaudeMiniApp\data`，和啟動時的工作目錄無關。
  - **便攜版**：exe 旁有 `config.yaml`，或發布包第一次執行（只有 `config.example.yaml`）時切到 exe 目錄；**否則維持啟動時的工作目錄**（`workdir_windows.go` 的 `firstRunWorkDir`）。也就是說，有人用捷徑的「開始位置」指向另一個放 `config.yaml` 的資料夾時，資料夾是靠啟動時的工作目錄決定的。登錄檔 `Run` 啟動時工作目錄不是那個資料夾，這點第 3.4 節要處理。
- 沒有設定檔時伺服器進入設定模式，`started.EntryURL()` 會帶 `?setup=` 憑證，使用者要在視窗裡完成設定。
- 自我更新（`internal/desktopupdate`）是原地替換 exe（舊檔改名成 `<exe>.old.<時間戳>`，下次啟動清掉），路徑不變。

### 桌面版的設定頁接法（可以照抄的樣板）

- 自我更新的「桌面專屬功能」是這樣接的：`internal/server/desktop_update.go` 定義 `DesktopUpdater` 介面，桌面端在 `main_windows.go` 呼叫 `server.SetDesktopUpdater(m)`；純伺服器版從不呼叫，`/desktop-update/*` 就一律回 404，前端（`internal/static/js/hooks/useDesktopUpdate.js`）看到 404 就不顯示桌面控制。路由只給擁有者（`desktopUpdateOwnerOnly`），POST 另外檢查同源（`desktopUpdateSameOrigin`）。`server` 套件因此不必 import Wails。
- 設定頁「一般」在 `internal/static/js/ui/GeneralSettings.js`，開關即時 PUT；`SettingsModal.js` 負責分頁。

### 安裝程式 `scripts/release/windows-installer.iss`

- Inno Setup，`PrivilegesRequired=lowest`，裝到 `{localappdata}\Programs\ClaudeMiniApp`，exe 名稱固定 `claude-miniapp-desktop.exe`。
- 只建開始功能表捷徑，和一個預設不勾的桌面捷徑（`[Tasks] desktopicon; Flags: unchecked`）。沒有 `[Registry]` 段、沒有 `[Run]` 段。
- 解除安裝只刪 `installed.flag`（`[UninstallDelete]`）。

### 純伺服器版 `cmd/server`

沒有服務安裝、沒有開機設定，文件也沒寫怎麼用工作排程器或 systemd 開機啟動。

### CI

`.github/workflows/ci.yml` 跑在 `windows-latest`：`go test ./internal/... ./cmd/...` 與 `node --test scripts/*.test.cjs`，所以碰登錄檔的測試可以在 CI 上跑。

## 3. 建議做法

### 3.1 範圍

- 做：Windows 桌面版的開關、啟動時縮到系統匣、安裝程式的選項與解除安裝清理。
- 不做：純伺服器版的服務安裝（Windows 服務、systemd unit 產生器）。只在 README 或 `docs/` 補一小段工作排程器與 systemd 的範例即可，可選。
- 不做：開機時不用登入就跑（工作排程器「不論使用者是否登入」或 Windows 服務）。桌面版需要使用者的桌面工作階段、WebView2 和 `%LOCALAPPDATA%`，登入後啟動才對。

### 3.2 機制：`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

- 值名稱固定 `ClaudeMiniApp`（安裝版和便攜版共用同一個名稱，所以同一個帳戶只會有一個開機項目）。
- 值內容：`"<exe 完整路徑>" --autostart`（便攜版可能多一個工作目錄參數，見 3.4）。
- 選 `Run` 的理由：不需要系統管理員權限（安裝程式本來就是 `lowest`），Windows「設定 → 應用程式 → 啟動」和工作管理員都看得到、使用者自己關得掉，解除安裝也好清。工作排程器和啟動資料夾捷徑都比較難判斷現況。
- **登錄檔就是唯一的真實狀態**，不要另外存在 DB 或 `config.yaml`。開關讀出來是什麼，就看登錄檔現在有沒有這個值，避免兩邊不同步。

### 3.3 新的啟動參數 `--autostart`

- 在 `updater.HandleHelperMode()` 之後才解析，不能影響 helper 模式。
- 有 `--autostart` 時主視窗用 Wails 的隱藏選項建立（`WebviewWindowOptions.Hidden`，實作時以 beta.26 實際欄位為準），只出現系統匣圖示；從系統匣點開跟現在一樣。
- 伺服器照常啟動，Telegram、網頁、MCP 都和平常一樣可用。
- 例外：伺服器是設定模式（`EntryURL` 帶 `?setup=`）時，忽略 `--autostart` 直接顯示視窗，不然使用者永遠看不到設定畫面。
- 已經有一份在跑時，第二份帶 `--autostart` 啟動不要把視窗叫出來（`OnSecondInstanceLaunch` 的 `SecondInstanceData` 有參數可以判斷）。沒帶參數的第二次啟動維持現在的行為（叫出視窗）。
- 不帶參數直接點捷徑的行為完全不變。

### 3.4 便攜版的路徑與工作目錄

- 安裝版路徑固定，自我更新也是原地替換，所以寫一次就一直有效。
- 便攜版用打開開關那一刻的 `os.Executable()`。如果當時的工作目錄不是 exe 目錄（也就是 2 節講的「設定檔在捷徑開始位置」的情況），把那個工作目錄一起寫進參數，例如 `--workdir "<目錄>"`，開機啟動時在 `chdirToExeIfConfigured` 之前先切過去，確保開機跑起來用的是同一份 `config.yaml` 和資料。安裝版不需要這個參數（`setDesktopWorkDir` 本來就不看工作目錄）。參數名稱由實作者決定。
- `go run` 的暫存 exe（路徑在暫存資料夾或 `go-build` 底下）不允許打開，回錯誤說明原因。

### 3.5 狀態判斷

`GET` 回傳的狀態至少分這幾種，設定頁各有一句說明：

| 狀態 | 條件 | 設定頁顯示 |
| --- | --- | --- |
| 關 | 沒有 `ClaudeMiniApp` 值 | 開關關 |
| 開 | 值指向目前這個 exe（路徑大小寫不分、正規化後比對），參數一致 | 開關開 |
| 路徑失效 | 值存在，但指向的檔案不存在，或指向另一個 exe（例如便攜版搬家、同時有安裝版和便攜版） | 開關顯示開，旁邊寫「開機項目指向的程式已移動或不是這一份」，按一次開關會改寫成目前這個 exe |
| 被 Windows 停用 | 值存在，但使用者在工作管理員或「設定 → 啟動」把它關了（`HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run` 裡同名值標記為停用） | 寫「已在 Windows 啟動應用程式中停用」 |

被 Windows 停用時，建議：使用者在設定頁明確再打開一次，就刪掉 `StartupApproved\Run` 裡的同名值，恢復成啟用；平常讀取不要動它。實作者若判斷直接請使用者去 Windows 設定裡重開比較穩，也可以，只要畫面說清楚。

### 3.6 後端與設定頁

- 照 2 節的自我更新樣板：`internal/server` 定義一個小介面（例如 `DesktopAutostart`：`Status()`、`Set(enabled bool)`），桌面端在 `main_windows.go` 註冊實作；純伺服器版不註冊，路由回 404。
- 路由例如 `GET /desktop-autostart`、`PUT /desktop-autostart`（`{"enabled": true}`），只給擁有者，PUT 檢查同源，訪客與 MCP service token 一律拒絕，和 `/desktop-update/*` 同規則。
- 登錄檔讀寫放在 `cmd/desktop`（或新的 Windows 專用小套件），`server` 套件不 import `golang.org/x/sys/windows/registry`。新套件要在 `internal/arch/arch_test.go` 登記層級（`docs/spec/backend-architecture.md`）。
- 設定頁「一般」加一列「開機時自動啟動」，說明文字例如「登入 Windows 後在背景啟動，縮在系統匣」。`GET` 回 404 時整列不顯示；回錯誤時顯示讀取失敗，不要假裝是關。
- 擁有者從瀏覽器或 Telegram 打開設定頁也看得到這個開關（設定的是跑伺服器的那台電腦），這和自我更新允許遠端操作一致。實作者若判斷只在桌面視窗裡顯示比較好，也可以。

### 3.7 安裝程式

- `[Tasks]` 加一個預設不勾的選項，例如 `Name: autostart; Description: "Start Claude MiniApp when I sign in to Windows"; Flags: unchecked`。
- 勾選時寫入和 3.2 **完全相同格式**的值（`"{app}\claude-miniapp-desktop.exe" --autostart`），這樣裝完打開設定頁會顯示「開」。
- 解除安裝時刪掉 `ClaudeMiniApp` 值，但只在它指向 `{app}` 底下時刪（不要刪掉使用者另一份便攜版的項目）。只用 `[Registry]` 的 `uninsdeletevalue` 不夠：安裝時沒勾、之後在設定頁打開的情況不會被記到解除安裝紀錄，所以要在 `CurUninstallStepChanged` 裡用程式判斷後刪除。
- 升級安裝（覆蓋安裝）時，沒勾這個選項不要刪掉使用者在設定頁打開的項目。
- 安裝程式有 `SmokeTestRoot` 測試模式，值名稱要跟著 `ProductId` 換，避免 smoke 測試寫到真的開機項目。

### 3.8 PR 切法

一支 PR 就好（使用者要求獨立功能）。內容太大的話可以拆成「`--autostart` 參數與隱藏啟動」和「開關、路由、設定頁、安裝程式」兩支，前者先進。版本號照專案平常的發版流程處理，這支不用動。

## 4. 驗收

### 自動測試（CI 上 windows-latest 會跑）

- 參數組字串與解析：exe 路徑含空格、含中文、便攜版有工作目錄參數、安裝版沒有。
- 狀態判斷純函式：關、開、路徑失效（檔案不存在／指向別的 exe）、大小寫不同但同一個檔、被 Windows 停用。
- 登錄檔讀寫：用測試專用的子機碼或值名稱，測完清掉，不碰真的 `Run`。打開、關閉、重複打開（冪等）、改寫失效路徑。
- 路由：純伺服器版回 404；訪客、MCP token 被拒；PUT 非同源被拒；擁有者可讀可改。
- `--autostart`：設定模式時仍顯示視窗；第二份帶 `--autostart` 不叫出視窗；不帶參數行為不變；helper 模式不受影響。
- 前端（`scripts/*.test.cjs`）：404 不顯示開關、讀取失敗的提示、四種狀態的文字。

### 實機（Windows 10／11，安裝版與便攜版各一次）

1. 設定頁打開開關 → 「設定 → 應用程式 → 啟動」看得到 Claude MiniApp。
2. 登出再登入（或重開機）→ 沒有視窗跳出，系統匣有圖示，手機 Telegram 和瀏覽器連得上。
3. 從系統匣點開視窗正常；再點一次捷徑只叫出同一個視窗，不會開第二份。
4. 關掉開關 → 登出再登入不會啟動。
5. 便攜版打開開關後把資料夾搬走 → 設定頁顯示路徑失效；按一下改寫後重開機正常。
6. 在工作管理員把它停用 → 設定頁顯示被 Windows 停用。
7. 安裝程式勾選開機啟動 → 裝完設定頁顯示開；解除安裝後 `Run` 裡沒有 `ClaudeMiniApp`。
8. 開機自動啟動狀態下觸發一次自我更新 → 更新後的程式下次開機仍會自動啟動。

## 5. 交付規則

- 細節（參數名稱、API 形狀、文字、檔案放哪）由實作者判斷，照現有程式風格。
- 只有在做法會違反第 1 節的目標（開機後自己跑起來、獨立功能），或發現 2 節寫的現況和程式不符而影響做法時，才回頭問使用者。
- 完成後把這份文件移到 `docs/plan/done/`，並更新 `docs/plan/todo.md`（`CLAUDE.md` 的文件維護規則）。
