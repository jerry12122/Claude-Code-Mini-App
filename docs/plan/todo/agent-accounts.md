# Agent 帳號（多帳號）

狀態：已實作（2026-12-19，#52–#56）。待驗：在瀏覽器上實際看過設定頁、切換對話框與提醒卡；用真的 codex 試對話紀錄搬移；macOS 鑰匙圈登入的帳號登入狀態顯示。分五支 PR：

1. 後端基礎：`agent_profiles` 設定與資料表、`sessions.agent_profile`、子程序環境套用（本文件隨這支加入）
2. 額度分帳號：`quota.Service` 以 `agent:帳號` 為 key，額度守門與自動續跑看會話自己的帳號
3. 設定頁「Agent 帳號」與新會話的帳號選單、MCP `create_session` 的 `profile`
4. 既有會話切換帳號與工作目錄（帶著對話過去，失敗就重開附摘要）
5. 額度用完時提醒切到另一個帳號繼續

## 範圍

只有 Claude（`CLAUDE_CONFIG_DIR`）與 Codex（`CODEX_HOME`）。
agy 的訂閱登入存在系統憑證管理員、整台機器一份，沒辦法分帳號；Cursor、Kiro 不做。

## 規則

- 帳號＝一組環境變數差異：`env`（設定）與 `unset`（從伺服器環境移除）。組環境順序：
  `os.Environ()` → 移除 `unset` → 套上 `env` → 各 runner 自己強制的變數（`claudeEnv`／`codexEnv`）。
  Windows 的變數名稱比對不分大小寫。實作在 `internal/agent/account.go`。
- `config.yaml` 的 `agent_profiles` 用 yaml.v3 另外解析：viper 會把 map 的 key 轉成小寫。
- 只展開值開頭的 `~`（`~`、`~/`、`~\`），換成伺服器程序的家目錄；`CLAUDE_CONFIG_DIR`、`CODEX_HOME` 展開後必須是絕對路徑。
- 來源：`config.yaml`（唯讀）＋設定頁（SQLite `agent_profiles`），同名以 `config.yaml` 為準。
  合併由 `server` 注入 `ws.SetAccountSource`。
- 預設設定目錄（沒選帳號、或帳號沒設 `CLAUDE_CONFIG_DIR`／`CODEX_HOME` 時用的位置）：設定頁指定 → `config.yaml` 的
  `agent_config_dirs` → 伺服器啟動時的環境變數 → `~/.claude`、`~/.codex`。指定的位置用 `os.Setenv` 套到 miniapp 自己的環境，
  子程序與讀檔（`agent.AccountConfigDir`）一起換；Windows「重新載入環境變數」後再套回去。實作在 `internal/agent/configdir.go`。
  首次設定精靈在自動找不到時讓使用者填，寫進 `agent_config_dirs`；指定的資料夾必須已經存在。
- 會話的 `agent_profile` 為空字串＝伺服器自己的環境（升級前的會話都是這樣，行為不變）。
  新會話沒指定時用預設帳號：有勾預設的取它，都沒勾時用伺服器預設登入（#67 之前是取列表第一個）。
  請求裡的 `@server`（`agent.ServerAccountName`）明確指定伺服器預設登入，存成空字串；帳號選單只要有一個帳號就顯示，
  第一個選項是伺服器預設登入。
- 帳號資訊（`agent.ReadAccountIdentity`）：Claude 讀 `.claude.json` 的 `oauthAccount.emailAddress`（設了 `CLAUDE_CONFIG_DIR`
  時在該目錄，否則在家目錄）與 `.credentials.json` 的 `subscriptionType`；Codex 解 `auth.json` 的 `id_token`（不驗簽，只顯示）
  取 email 與 `chatgpt_plan_type`。設了 API key 時只顯示「API key」。API 的 `identity`／`default_identity` 只給擁有者，不含 token。
  沒加帳號時，讀得到 email 或看得出已登入就在新建會話顯示伺服器預設登入。
- 2026-12-21 使用者決定：同一個會話在不同帳號的對話紀錄不相通，既有會話的「切換啟動設定」只顯示帳號、不能切換，帳號只在新建會話時選。
  後端 `POST /sessions/:id/launch` 仍接受 `agent_profile`（額度用完的切換卡片還在用），是否一起拿掉待決定。
- 2026-12-21 使用者決定：既有會話不需要換工作目錄，「切換啟動設定」整個拿掉（標題列按鈕與對話框）。
- 2026-12-22 使用者決定：既有會話加回唯讀的帳號顯示（只顯示、不能切）。桌面放在會話名稱下面的工作目錄前，手機放在「會話資訊與操作」裡。
  `POST /sessions/:id/launch` 只留給額度用完的切換卡換帳號，帶 `work_dir` 一律回 400；工作目錄只在新建會話時選。
- 會話指定的帳號不存在時不執行、不退回預設帳號，避免把對話寫進別的帳號。
- 環境變數的值不送到前端、分享頁、MCP 或日誌；網頁上只能設白名單內的變數（`agent.WebAllowedEnvKeys`）。

## 對話紀錄位置（切換時要搬）

- Claude：`<CLAUDE_CONFIG_DIR>/projects/<工作目錄把非英數換成 ->/<session id>.jsonl`。
  2026-12-19 以 Claude Code 2.1.353 實測：換設定目錄後 `--resume` 回 `No conversation found`；
  把 jsonl 複製到新設定目錄（新工作目錄的資料夾）後可以 resume。
- Codex：`<CODEX_HOME>/sessions/年/月/日/rollout-…-<thread id>.jsonl`，尚未實測。
