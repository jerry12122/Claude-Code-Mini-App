## Context

授權目前有兩條路：

- **回合中途詢問**：Claude 的權限詢問工具與 ACP agent 都走 `askUser`，在記憶體登記一筆 `pendingPermEntry` 並阻塞等待。這筆登記以會話為鍵，沒有自己的 ID。
- **回合結束後重跑**：Claude 的 `permission_denials` 存進 `pending_denials`，按允許會重跑整個回合。

`permResolve` 只看會話，不分辨是哪一次請求。若 Telegram 直接沿用，舊訊息上的按鈕可能放行之後的另一個請求。

`internal/tg` 只會送訊息，專案裡沒有任何接收 Telegram 更新的程式。App 鎖定的原則是「鎖人不鎖工作」，通知不受影響。

## Goals / Non-Goals

**Goals**

- 不開 App 就能看清楚並回答一次授權。
- 按鈕只對它所屬的那一次請求有效，且只認通知的收件人。

**Non-Goals**

- 回合結束後重跑的授權、auto 模式的「跳過授權重跑」、Shell 確認、密文卡、工作室批准卡與 agent 提問，這些維持「請開啟 App」。
- 「允許並記住」或切換權限模式。
- webhook、群組聊天、從 Telegram 送訊息給 agent。

## Decisions

### 只做回合中途的授權

這條路有明確的等待者，回答後立刻繼續。重跑型的授權會放行整個工具並重跑回合，影響比畫面上的單一指令大，不適合在通知上一鍵決定。

### 每次請求配一個隨機 ID

`pendingPermEntry` 加上 128 位元隨機 ID，按鈕資料帶這個 ID 與決定，長度在 Telegram 的 64 位元組上限內。比對 ID 與接受決定在同一把鎖內完成，先到先贏，App 與 Telegram 共用同一個結果。ID 只存在記憶體，重啟後舊按鈕自然失效。

### 只認收件人本人

按鈕回覆的使用者 ID 必須等於當初通知的收件人，而且目前仍在白名單內。兩者缺一就拒絕。

### 看不到完整內容就不給允許

訊息以純文字送出，不用 Markdown，避免內容改變版面。內容會列出這次呼叫的每一個參數，控制字元與改變文字方向的字元寫成看得見的代碼。工具名稱加內容超過單則上限、ACP agent 沒有提供完整參數（`rawInput`），或 agent 沒有「允許一次」可選時，只附「拒絕」並註明到 App 查看。不採用截斷後仍可允許，因為使用者會放行自己沒看到的部分。

### App 鎖定啟用時不給允許

鎖定的用途是防止別人拿到已登入的手機。Telegram 按鈕不經過鎖定，所以啟用鎖定時只保留「拒絕」。按下時會再檢查一次，訊息送出後才啟用鎖定也擋得住。設定頁要說明這個限制。

### 用 long polling 接收

伺服器對 `getUpdates` 做 long polling，只訂閱 `callback_query`。自架環境多半沒有公開網址，不選 webhook。開關關閉或沒有 bot token 時不輪詢。遇到 409（已有 webhook 或另一個接收者）時不刪除對方的 webhook，改為每 60 秒重試，並在設定頁顯示衝突。衝突期間按鈕收不到回應，所以授權通知改送原本的文字。

### 適用的 agent

不判斷 agent 名稱，凡是走 `askUser` 的請求都適用。Claude 與 Antigravity 已用真實 CLI 測過；Kiro 走同一條路，但本機未登入，沒有實測。Codex 以完整權限執行、Cursor 是一次性執行，兩者不會在回合中途詢問。

## Implementation Contract

**行為**

- 開關關閉時，通知文字與現在完全相同，也沒有任何輪詢。
- 開關開啟且發生回合中途授權時，收件人收到會話名稱、工具名稱、完整內容與按鈕。按下後約數秒內訊息改為「已允許」或「已拒絕」，回合繼續。
- 從 App 回答、回合中斷或請求取消時，Telegram 訊息改為對應結果並移除按鈕。

**介面**

- 一般設定新增 `telegramPermissionButtons`（布林，預設 `false`），缺欄位即關閉。
- 按鈕資料格式：`perm:<id>:a` 或 `perm:<id>:d`。
- `GET /settings/telegram-buttons`（擁有者限定）回傳 `available`、`state`（`off`／`starting`／`ok`／`conflict`／`error`）、`app_lock`，設定頁據此顯示接收狀態。

**失敗處理**

- ID 不存在或已回答：以 Telegram 的按鈕提示顯示「這個請求已處理或已失效」，不改任何狀態。
- 身分不符：不動作，寫一筆日誌（只含使用者 ID）。
- 按鈕訊息送不出去：寫日誌並改送原本的通知；App 內的授權面板照常可用。
- 日誌不得出現 bot token 與工具內容。

**範圍**

- 包含：`askUser` 產生的請求、設定開關、接收迴圈。
- 不包含：Non-Goals 列出的項目。

**驗收**

- `go test ./internal/tg ./internal/ws ./internal/server ./internal/arch` 通過，並完成任務 4.1 的手機實測。

## Risks / Trade-offs

- 指令內容可能含敏感資料並送到 Telegram → 預設關閉，開啟時說明，並更新隱私文件。
- Telegram 帳號被盜等於能放行指令 → 只能單次允許、不能改權限模式，且可用 App 鎖定取消允許按鈕。
- 送訊息與回答可能交錯 → 訊息送達後再檢查一次請求是否還在等待，不在就立即改成結果。
- 同一 token 跑兩份 MiniApp 會互搶更新 → 409 時顯示衝突，不自動搶回。
