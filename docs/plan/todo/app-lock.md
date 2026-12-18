# 功能計劃：App 鎖定（PIN／生物辨識）

> 狀態：規劃草案，未實作（使用者規則：開發任務先規劃不實作）
> 建立日期：2026-12-18
> 對照程式：main `f2ff150`（v0.28.0 之後）
> 目標：擁有者離開裝置一段時間後，miniapp 自動鎖住；要輸入 PIN 或用指紋／Face ID 才能再看到會話、送訊息或批准授權。背景任務照跑，不受鎖定影響。

---

## 0. 「鎖定」指什麼

「鎖定」沒有更多說明，讀程式後有三種可能：

| 讀法 | 內容 | 本計劃 |
|---|---|---|
| A. App 鎖 | 像銀行 App：閒置或切到背景後鎖畫面，PIN／生物辨識解鎖 | **採用，下面全部在講這個** |
| B. 緊急全部鎖住 | 手機掉了時，一鍵讓所有裝置立刻鎖住或登出 | 併入 A 的第一版（§4.5「全部鎖定」） |
| C. 鎖會話 | 把某個會話設成唯讀、不能送訊息或刪除 | 不在本計劃；若要的是這個，另開一份 |

---

## 1. 現況盤點

### 1.1 三個入口怎麼登入

| 入口 | 登入方式 | 登入後多久有效 | 問題 |
|---|---|---|---|
| 瀏覽器 | web 密碼 → `auth.Store` token，前端存 `localStorage`（`core.js` `cc_web_session_token`） | `web.session_ttl` 預設 `168h`，每次請求延長（滑動） | 電腦開著分頁離開，7 天內誰都能操作 |
| Telegram Mini App | `initData` 換 `tg_` token（`api/auth.go` `Telegram`），存 `sessionStorage` | 同上 168h 滑動 | **沒有第二道關卡**：拿到解鎖的手機、Telegram 開著，就能點進來 |
| Wails 桌面 | 視窗開 `http://127.0.0.1:<port>`，跟瀏覽器一樣用密碼登入、存 `localStorage` | 同瀏覽器 | 電腦沒鎖屏時任何人可用；關視窗只是隱藏到系統匣 |

其他身分不受本計劃影響：
- 分享訪客（`X-Share-Token` + PIN，`api/share.go`）：本來就只看得到被分享的會話。
- MCP token、內部 CLI bridge（loopback + 每程序密鑰）：給 agent 用，不能鎖，否則 agent 會卡住。
- `no_auth` 模式：沒有身分可言，鎖定只能做成純前端遮罩，**不支援**（設定頁顯示原因）。

### 1.2 可以沿用的零件

- `auth.Store`：每個 token 已有 `exp` 與 `revoked` channel；`auth_middleware.go` 把 `auth_revoked` 放進 Locals，WebSocket 收到就斷線。鎖定可以照這個模式加一個 `locked` 訊號。
- web 密碼的 bcrypt 與 `password_change.go` 的「明確 Bearer + JSON」寫法（防 CSRF），PIN 設定 API 照抄。
- `api/ratelimit.go` 的 `LoginFailureLimiter`、`db.TryJoin` 的 PIN 錯誤次數鎖定（分享功能），可以參考做 PIN 錯誤上限。
- 前端 `visibilitychange` 已在多處使用；Telegram SDK（`vendor/telegram-web-app.js`，2026-11-05 版）已含 `BiometricManager`、`SecureStorage`、`DeviceStorage`。
- `internal/vault`（臨時密文）：鎖定時可以選擇一起清空。

### 1.3 沒有的東西

- 沒有任何「閒置」概念：前端輪詢與 WebSocket 心跳都會延長 token，伺服器分不出人在不在。
- 沒有 WebAuthn／Windows Hello。
- 桌面程式沒有監聽 Windows 鎖屏（`WTSRegisterSessionNotification`）。

---

## 2. 設計原則

1. **鎖在伺服器，不只是畫面**：鎖住時後端對擁有者 API 回 `423 Locked`，WebSocket 斷線。只蓋一層前端遮罩的話，開 DevTools 或直接打 API 就繞過了。
2. **鎖人不鎖工作**：鎖定不停 agent、不停佇列、不停額度自動復原；Telegram 通知照發。等待中的授權卡（5 分鐘 TTL）解鎖後還能批准。
3. **預設關**：既有使用者升級後沒有任何改變，要在設定頁自己打開。
4. **每台裝置各自鎖**：手機鎖住不影響桌面；另外提供「全部鎖定」。
5. **不新增 Go 相依**；前端照舊不用 npm。

---

## 3. 建議第一版

### 3.1 使用者看到的樣子

- 設定 → 新分頁「安全」：
  - 「App 鎖定」開關（預設關）。打開時要先設 4–8 位數 PIN（輸入兩次）。
  - 「閒置多久後鎖定」：1／5（預設）／15／30 分鐘。
  - 「切到背景就鎖」：立即／1 分鐘／跟閒置時間相同（預設：Mini App 立即、瀏覽器與桌面跟閒置相同）。
  - Mini App 裡才出現：「用指紋／Face ID 解鎖」開關。
  - 「全部鎖定」按鈕：所有登入中的裝置立刻鎖住。
- 頂欄（或側欄底部）一顆鎖頭按鈕：手動立刻鎖住這台。
- 鎖定畫面：整頁蓋住，只有 PIN 數字鍵盤（手機）或輸入框（桌面）、生物辨識按鈕、「忘記 PIN」。**背景不顯示任何會話內容**（不做毛玻璃預覽，避免漏字）。
- 解鎖後回到原本的畫面，草稿保留（草稿本來就存本機 `composerDrafts`）。

### 3.2 什麼時候算「閒置」

- 只把**人的操作**算活動：按鍵、點擊、捲動、觸控（前端節流，每 30 秒最多回報一次 `POST /auth/activity`）。
- 輪詢、WebSocket 心跳、重連**不算**，但仍維持 token 有效（現有行為）。
- 伺服器記每個 token 的 `last_activity`。任何擁有者請求進來時，若 `now - last_activity > 閒置時間`，當場把這個 token 標成鎖住並回 423。這樣電腦睡眠、手機 WebView 被凍結、前端計時器沒跑，回來第一個請求一樣會被擋。
- 前端另外自己計時，到點就主動蓋上鎖定畫面（不必等下一個請求）。

### 3.3 各入口的規則

| 入口 | 新登入時 | 解鎖方式 |
|---|---|---|
| Telegram Mini App | **一律從鎖住開始**（`initData` 換到的新 token 帶 locked）。否則關掉重開 Mini App 就繞過了。解鎖後 1 分鐘內重開不用再解（寬限期，記在使用者層級） | PIN，或生物辨識（§3.5） |
| 瀏覽器 | 剛用 web 密碼登入 = 已解鎖（密碼就是更強的因素） | PIN；也可以直接用 web 密碼解 |
| 桌面 | 同瀏覽器 | 同瀏覽器；Windows Hello 留到第二期 |

### 3.4 後端改動

- `internal/auth`：
  - `sessionEntry` 加 `locked bool`、`lastActivity time.Time`、`lockCh chan struct{}`（鎖住時 close，WebSocket 據此斷線；解鎖時換新的）。
  - 新方法：`Lock(token)`、`LockAll()`、`Unlock(token)`、`Touch(token)`、`CheckIdle(token, idle) (locked bool)`。
  - Telegram 的 tokens 另外依 `tg_id` 記 `unlockedUntil`（寬限期），讓同一使用者新開的 token 決定要不要從鎖住開始。
- `internal/db`：新表 `app_lock`（單列）：`enabled`、`pin_hash`（bcrypt）、`idle_seconds`、`background_policy`、`failed_count`、`blocked_until`；新表 `biometric_keys`：`tg_id`、`device_id`、`key_hash`、`created_at`。設定用一般 migration，不放 `config.yaml`（設定頁要能改，且不該寫回含密碼雜湊的設定檔）。
- `server/auth_middleware.go`：在 TG session 與 web session 兩個分支驗證通過後，加一步鎖定檢查；鎖住回 `423 {"error":"locked","code":"app_locked"}`。白名單路由（不檢查鎖定）：`/auth/unlock`、`/auth/lock-status`、`/auth/logout`、`/config`、靜態資源。MCP、訪客、CLI bridge 分支不經過這段。
- 新 API（`internal/api/applock.go`，全部 owner-only、明確 Bearer + JSON）：
  - `GET /auth/lock-status`、`POST /auth/lock`、`POST /auth/lock-all`、`POST /auth/unlock`（`{pin}` 或 `{biometric_key}` 或 web 的 `{password}`）、`POST /auth/activity`。
  - `PUT /settings/app-lock`：開關、改 PIN（要先通過舊 PIN 或 web 密碼）、閒置時間。
- PIN 錯誤：同一使用者連續 5 次錯 → 15 分鐘內不接受 PIN，並發一則 Telegram 通知「有人在 <入口> 輸錯 PIN 5 次」；瀏覽器／桌面的 token 直接撤銷，要重新用 web 密碼登入。計數存 DB，重啟不歸零。
- WebSocket：`ws` 連線在 `auth_revoked` 旁邊多監聽 `lockCh`，收到就送一則 `{"type":"app_locked"}` 後關閉；前端收到就蓋上鎖定畫面，不要當成斷線重連。
- 不開新套件：`internal/auth`（`arch_test.go` 的 L0）只放記憶體狀態，不碰 DB；PIN 雜湊、錯誤次數等落盤的部分放 `internal/db`，由 `internal/api`（L6）串起來，符合現有分層。

### 3.5 Telegram 生物辨識怎麼接

Telegram 的 `BiometricManager`（Bot API 7.2+）不會告訴伺服器「指紋過了」，它只是在裝置的安全區存一串 token，通過指紋／Face ID 才交出來。所以：

1. 使用者在 Mini App 設定裡打開「用指紋解鎖」→ 先用 PIN 解鎖一次 → 伺服器產生 32 位元組隨機 `biometric_key`，只存雜湊（綁 `tg_id` + `BiometricManager.deviceId`）並把原值回給前端。
2. 前端呼叫 `biometricManager.updateBiometricToken(key)` 存進裝置，然後丟掉記憶體裡的值。
3. 解鎖時 `biometricManager.authenticate({reason:"解鎖 miniapp"}, cb)`，成功會拿到 token → `POST /auth/unlock {biometric_key}`。
4. 改 PIN、「全部鎖定」或在桌面按「移除所有生物辨識」時，伺服器刪掉雜湊；裝置上的舊值自然失效。
5. Telegram 版本太舊（`!isVersionAtLeast('7.2')`）或 `isBiometricAvailable=false` 時不顯示這個選項。Telegram Desktop 沒有生物辨識，只能用 PIN。

### 3.6 前端改動

- 新元件 `ui/AppLockScreen.js`：全頁覆蓋（`position:fixed; inset:0; z-index` 高於所有 dialog）、PIN 鍵盤、錯誤剩餘次數、生物辨識按鈕。鎖住時把主內容 `inert` 並移出 DOM 渲染（不只是蓋住），避免讀屏或選取漏字。
- 新 hook `hooks/useAppLock.js`：活動偵測與節流回報、前端閒置計時、`visibilitychange` 與 Telegram `deactivated`／`activated` 事件、收到 423 或 `app_locked` 時切換狀態。
- `core.js` 的統一 fetch：碰到 423 不當錯誤 toast，改觸發鎖定；解鎖後自動重送被擋的那一個請求（只限 GET；POST 讓使用者自己再按一次，避免重複送出訊息）。
- 設定頁加「安全」分頁。
- 鎖住期間停掉 30 秒輪詢與每秒 `/events` 重連，解鎖後恢復（順便省電）。

### 3.7 「忘記 PIN」

- 瀏覽器／桌面：用 web 密碼解鎖，解開後到設定改 PIN。
- Mini App：在鎖定畫面說明「請到電腦上用密碼登入後重設 PIN」。
- 都沒辦法時：在電腦上執行 `claude-miniapp reset-app-lock`（或刪掉 `app_lock` 那一列）。這要能碰到電腦本機，所以不算後門。

### 3.8 測試

- Go：`auth.Store` 鎖定／閒置／寬限期單元測試；middleware 423 與白名單路由；MCP／訪客不受影響；PIN 錯誤上限跨重啟；WebSocket 收到鎖定會關閉；`arch_test`。
- 前端：`scripts/` 底下照既有瀏覽器測試寫一支 `app-lock.test.py`：閒置到點出現鎖定畫面、鎖住時 DOM 沒有會話文字、423 觸發鎖定、解鎖後草稿還在。
- 手機實機（這裡做不到，要使用者）：iOS／Android Telegram 的 Face ID／指紋、切到背景再回來、關掉重開 Mini App。

### 3.9 粗估

後端約 2 天、前端約 2 天、測試與文件約 1 天，共 **約 5 天**。生物辨識那段約佔其中 1 天；第一版不做的話約 4 天。

---

## 4. 第二期以後（可選）

1. **電腦鎖屏時一起鎖**：桌面程式用 `WTSRegisterSessionNotification` 接 `WTS_SESSION_LOCK`，收到就鎖住本機桌面視窗的 token（或全部）。要用 `x/sys/windows`，不用新相依。約 1 天。也可以和 SSH 遠端授權計劃共用「電腦鎖屏中」這個狀態。
2. **Windows Hello 解鎖桌面版**：走 WebAuthn platform authenticator。`127.0.0.1` 算安全環境，但 Wails v3 的 WebView2 是否支援 WebAuthn 要先實測；區網 `http://` 的瀏覽器不是安全環境，一定不能用。約 2 天＋實測。
3. **鎖住時通知不帶內容**：現在 `notify.include_prompt` 預設開，Telegram 通知會帶提示詞前 120 字，鎖定時照樣出現在手機通知列。可以加「鎖定中通知只寫『有新動態』」。約半天。
4. **鎖定時清空臨時密文**（`internal/vault`）：要不要做取決於你把秘密放進去後是否常離開。
5. **敏感操作每次都要 PIN**：例如開 Shell、批准 `rm`、建立分享連結。這跟 App 鎖是不同的東西，比較接近「二次確認」。

---

## 5. 待使用者決定

1. 要的是不是 §0 的 A（App 鎖）？還是其實是 C（鎖會話）？
2. 第一版要不要包含 Telegram 生物辨識（+1 天），還是先只做 PIN？
3. 閒置預設 5 分鐘、Mini App 一切到背景就鎖，這兩個預設可以嗎？
4. Mini App 每次重開都要解鎖（1 分鐘寬限），可以接受嗎？這是 Telegram 端要有意義的前提，但會比現在多一步。
5. 第二期 1（電腦鎖屏時一起鎖）要不要一起排進第一版？

## 6. 已知限制

- 鎖定擋的是「拿到你已解鎖裝置的人」，擋不了已經控制你電腦的程式（它可以直接讀資料庫或設定檔）。
- PIN 只有 4–8 位數，安全性靠錯誤次數上限；伺服器上的 bcrypt 雜湊若外洩，可在短時間被窮舉，所以 PIN **不能**取代 web 密碼。
- Telegram 生物辨識的 token 由 Telegram App 保管，安全性取決於 Telegram 的實作。
