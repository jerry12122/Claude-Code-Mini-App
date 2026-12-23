# 從零開始使用

[← README](../README.zh-TW.md) · [English](getting-started.md)

完成這份教學後，你會在自己的電腦上啟動控制台，建立一個 Session，收到代理的第一則回覆。先完成本機使用，再選擇是否接 Telegram。

## 1. 下載控制台

到 [Releases](https://github.com/jerry12122/Claude-Code-Mini-App/releases/latest) 的 Assets 下載：

| 電腦 | 檔案 | 啟動方式 |
|---|---|---|
| Windows x64 桌面版（推薦） | `claude-miniapp-v版本-windows-amd64-setup.exe` | 安裝目前使用者後，從開始功能表啟動 |
| Windows x64 便攜／server | `claude-miniapp-v版本-windows-amd64.zip` | 完整解壓；桌面版：`claude-miniapp-desktop.exe`；純伺服器：`claude-miniapp.exe`，二選一 |
| Linux x64 | `claude-miniapp-v版本-linux-amd64.tar.gz` | 在解壓目錄執行 `./claude-miniapp` |
| 其他平台／架構 | 沒有對應的預編譯包 | 見下方[從原始碼建置](#從原始碼建置)，CLI 本身也須支援該環境 |

Setup 不需管理員權限，固定安裝到 `%LOCALAPPDATA%\Programs\ClaudeMiniApp`，建立開始功能表項目，並提供選用的桌面捷徑。設定、資料庫、日誌與附件使用 `%LOCALAPPDATA%\ClaudeMiniApp\data`，WebView2 profile 位於其中的 `webview2` 子目錄；解除安裝會保留資料。既有便攜版使用者請在[首次啟動前手動遷移](#便攜版遷移至安裝版)。

不要選 GitHub 自動產生的「Source code」壓縮檔，除非要自行建置。server 需解壓**整個資料夾**到可寫入的位置，保留 `internal/static/` 與 server 執行檔的相對位置。桌面 EXE 已內嵌前端，可單獨執行；既有便攜版設定與資料請保留原位。獨立的 `claude-miniapp-desktop-v版本-windows-amd64.exe` 供程式內更新使用。使用下載版不需要安裝 Go 或 Node.js；你選的代理 CLI 可能另有需求。

Windows 桌面版需要 [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/)。Setup 會檢查，缺少時執行隨包附帶、具有 Microsoft 簽章的 bootstrapper，需連網下載 Runtime。若失敗（包含離線且缺 Runtime），請從該微軟頁面安裝 Runtime，再重試 Setup；便攜版需自行安裝。應用程式與 Setup 未簽章，若 SmartScreen 攔截，先確認檔案來自本專案 Release，再點「其他資訊 → 仍要執行」。

## 2. 安裝並登入一個代理

**只需安裝你要使用的那一個。** 在執行控制台的電腦、同一個作業系統使用者帳號下安裝及登入；手機只負責操作畫面。代理帳號需具備對應服務的使用權限與額度。

| 選單中的代理 | 官方安裝／登入說明 | 控制台需要找到的命令 |
|---|---|---|
| Claude | [Claude Code 快速開始](https://code.claude.com/docs/en/quickstart) | `claude` |
| Codex | [Codex CLI](https://developers.openai.com/codex/cli/) | `codex` |
| Cursor | [Cursor CLI 安裝](https://cursor.com/docs/cli/installation) | `cursor-agent` |
| Kiro ACP | [Kiro CLI](https://kiro.dev/docs/cli/) | `kiro-cli` |
| Antigravity | [Antigravity CLI](https://antigravity.google/docs/overview?tab=cli) | `agy` |

例如，選 Claude 時依官方文件安裝：

Windows PowerShell：

```powershell
irm https://claude.ai/install.ps1 | iex
```

Linux／macOS：

```bash
curl -fsSL https://claude.ai/install.sh | bash
```

安裝後開啟新的終端機，執行 `claude --version`，再執行 `claude`，依提示完成登入並送一句「只回覆 OK，不要使用工具」。收到回覆後退出 CLI。其他代理同樣先依官方教學登入、在終端機完成一次對話；例如 Codex 第一次執行 `codex` 時會提供登入選項。

確認命令位置：Windows 用 `Get-Command claude`；Linux／macOS 用 `command -v claude`。選其他代理時替換命令名稱。找不到時先依安裝程式提示修正 PATH，再重新開啟控制台。

**Cursor 注意：** 官方目前使用 `agent` 命令，但本專案仍呼叫 `cursor-agent`。必須確認 `Get-Command cursor-agent`／`command -v cursor-agent` 能找到可執行檔；只有 `agent` 或 PowerShell alias 不代表此整合可用。若安裝版本未提供相容命令，先使用其他代理。

Windows 控制台不能直接使用只安裝在 WSL 裡的 CLI。若 CLI 裝在 WSL，請在同一個 WSL 環境執行 Linux server；工作目錄也使用該環境的路徑。

## 3. 建立設定檔

首次啟動時不必先建立 `config.yaml`，程式會開啟設定精靈；已有設定檔就直接沿用，絕不覆寫。依下方第 4 步啟動：桌面視窗會自動顯示精靈；純 server 版請開啟終端機或 `logs/server.log` 印出的完整本機設定網址（包含 `?setup=…`）。

精靈依序引導：

1. **本機 CLI 檢查：** 顯示已安裝的代理與版本；找不到時提供官方安裝連結，仍可完成設定。
2. **登入與儲存：** 輸入至少 8 個字元、最多 72 個 UTF-8 位元組的密碼，或產生隨機密碼並妥善保存；符號、Unicode 與兩端空格原樣保留，超長會拒絕而不截斷；空白與 `change-me` 不可使用。沒有特殊需求就保留連接埠 `8080`、資料庫路徑 `./claude-miniapp.db`；資料庫目錄必須已存在且可寫入。「允許區網裝置登入」預設關閉。
3. **Telegram Mini App：** 預設關閉。只用桌面版或瀏覽器不需要 Bot Token、網域或 Tunnel；有需要才開啟，填入 BotFather Token 與數字 Telegram User ID。Telegram 需要外部可連入的 HTTPS 網址，精靈不會建立 Tunnel。
4. **安裝 miniapp MCP：** 預設不裝。勾選後選要裝到哪些 agent（Claude Code、Codex、Cursor、Kiro、Antigravity），本機找得到 CLI 的會先勾好，並列出各自的設定檔位置。每個 agent 各產生一把 token，連同 `http://127.0.0.1:<埠>/mcp` 寫進它的設定檔（其他內容保留，原檔備份為 `.miniapp-bak`），MCP 服務隨之開啟；token 之後可在 設定 → MCP 個別撤銷。Claude 與 Codex 裝到第一頁的設定資料夾：有指定就用指定的，否則依伺服器環境的 `CLAUDE_CONFIG_DIR`／`CODEX_HOME`，沒設就用家目錄。
5. **確認並儲存：** 在程式工作目錄寫入最小必要的 `config.yaml`（安裝版為 `%LOCALAPPDATA%\ClaudeMiniApp\data`；便攜桌面版為 exe 旁）。連接埠未變時直接切到密碼登入；有變更則完整結束、重啟程式，再開啟畫面顯示的新網址。

設定 API 只接受帶有一次性設定憑證的本機連線。頁面讀到憑證後會從網址列移除；若儲存前重整，請重新開啟日誌中的完整網址。每次啟動憑證都會變更。完成後精靈與儲存 API 不提供編輯功能；之後需手動修改 `config.yaml` 再重啟。

**遠端 Linux server：** 在自己的電腦轉發相同連接埠到 server：

```bash
ssh -N -L 8080:127.0.0.1:8080 user@your-server
```

保持 SSH 執行，在自己電腦的瀏覽器開啟遠端 server 日誌中的完整 `http://127.0.0.1:8080/?setup=…` 網址。自己的 8080 埠必須空閒；Host 檢查要求轉發前後連接埠相同。首次設定不能使用區網網址或公開 Tunnel。

**檔案權限：** 網頁密碼只保存 bcrypt `web.password_hash`；Bot Token 仍是獨立的明文憑證。Unix 寫入權限為 `0600`；Windows 繼承資料夾權限，請放在私人且可寫入的資料夾。儲存需要支援硬連結的檔案系統（例如 NTFS）；若隨身碟寫入失敗，請移到支援且可寫入的磁碟後重試。

### 手動設定（選用）

也可略過精靈，在安裝版資料目錄或便攜／server 程式目錄建立以下 `config.yaml`，將佔位值換成可信本機工具產生的 bcrypt hash（或交由精靈產生並儲存）。不要把原始密碼放進 shell 參數或指令歷史。這份設定允許本機密碼登入，不需要 Telegram：

```yaml
no_auth: false
web:
  password_hash: "REPLACE_WITH_BCRYPT_HASH"
  allowed_cidrs:
    - "127.0.0.0/8"
    - "::1/128"
server:
  port: 8080
db:
  path: "./claude-miniapp.db"
```

舊的字串 `web.password` 會在下次啟動時原地轉為 bcrypt，成功後才使用設定；不建立明文備份，盡可能保留註解及未知設定。雙欄位、無效 hash、超過 72 UTF-8 bytes、認證欄位 alias／merge、遷移鎖、符號連結或替換失敗都會停止啟動，不會停用驗證或退回明文登入。Mini-App 的遷移會排他執行，偵測到外部改檔就中止；請勿同時手動編輯設定與啟動。

桌面視窗也使用同一個密碼。進階選項見[設定範本](../config.example.yaml)。精靈不提供 `no_auth`；正常使用請保留登入驗證。

### 修改網頁密碼

以網頁密碼登入後，開啟「設定 → 登入與鎖定 → 網頁密碼」，輸入目前與新密碼。符號、Unicode、空白原樣保留，沿用至少8字元／最多72個UTF-8位元組規則。儲存只寫bcrypt，所有密碼登入裝置（含已開啟的WebSocket）會登出，須用新密碼重新登入；Telegram、分享、MCP憑證、歷史與草稿保留。錯目前密碼或儲存失敗不會變更原密碼或撤銷登入。

## 4. 啟動與登入

**Windows 桌面版：** 安裝版從開始功能表啟動；便攜版雙擊 `claude-miniapp-desktop.exe`，視窗會自動開啟。首次啟動先完成精靈；已有設定時輸入原始密碼，不是設定檔內的 hash。

**Windows 純 server：** 在解壓資料夾開啟 PowerShell，執行：

```powershell
.\claude-miniapp.exe
```

**Linux server：** 在解壓資料夾開啟終端機，執行：

```bash
./claude-miniapp
```

server 啟動後保持終端機開著，在**同一台電腦**首次開啟日誌中含憑證的設定網址；完成後開啟 <http://127.0.0.1:8080>，輸入設定的密碼。不要同時啟動桌面版與 server 版占用同一個 port；桌面版已包含 server，也可用瀏覽器連入。

桌面版按 × 只會縮到系統匣；要關閉或套用修改後的設定，使用系統匣「結束」或 Ctrl+Q，再重開。若要登入 Windows 後自動在背景啟動，到 **設定 → 一般** 打開「開機時自動啟動」（預設關）。server 用 Ctrl+C 結束。修改 `config.yaml` 後需要重新啟動。純 server 若要開機啟動，可用工作排程器或 systemd，本程式不安裝系統服務。

## 5. 建立第一個 Session

1. 點側邊欄的 **＋**，開啟「新建 Session」。
2. 選擇第 2 步已安裝、登入並測試成功的代理。
3. 工作目錄填**執行 server 那台電腦上、已存在的專案資料夾絕對路徑**，例如 Windows 的 `C:/Users/你的帳號/Projects/demo` 或 Linux 的 `/home/你的帳號/projects/demo`。不是手機上的路徑，也不是 GitHub 網址；若尚無專案，先建立一個空資料夾。
4. 名稱可留空；權限維持預設，模型與 Effort 先留空，使用 CLI 自己的預設值。
5. 輸入「只回覆 OK，不要使用工具，也不要修改檔案」，按「建立並送出」。這是正常的模型請求，會使用代理帳號的額度。
6. **成功標準：** 畫面出現代理回覆，執行狀態結束，能再送第二則訊息。

若代理要求授權，先查看操作內容再決定是否允許，不需要為了跑通測試開啟全自動權限。沒有回覆時看下方[問題排解](#問題排解)。

Claude 顯示「需要你的回答」時，請按題目單選、多選或填寫「其他回答」，答完每題後按「送出回答」。這是需求確認，狀態會顯示「待回答」；送出後 Claude 會繼續原本的任務。重新連線可恢復尚未回答的問題，若不想繼續可按「中斷」。此功能不需要設定 `mcp_token`；重新啟動 server 會結束尚在等待的問答，屆時請重新提問。

模型選單會在背景載入。若只有「預設」，先等啟動抓取完成，或在模型選單最下面選「↻ 重新抓取模型清單」（設定 → 一般 也有同一個按鈕），再重新開啟對話。沒有安裝的代理抓取失敗不影響你已安裝的代理。

## 6. 選用：從 Telegram 開啟

先完成第 5 步。本節保留 **`no_auth: false`**，並讓同一台電腦上的 Tunnel 將公開 HTTPS 網址轉到本機 server。

### 建立 Bot（尚未設定時）

到 [@BotFather](https://t.me/BotFather) 送出 `/newbot`，依[官方建立步驟](https://core.telegram.org/bots/tutorial#obtain-your-bot-token)取得 Token。將 `bot_token: "你的 Token"` 加入 `config.yaml`；已在精靈填入就不必重建 Bot。

### 填入自己的 Telegram ID

取得自己的數字 User ID（設定範本使用 [@userinfobot](https://t.me/userinfobot)，這是第三方 Bot，僅用來查自己的 ID，不要提供 Token 或密碼）。將設定中的空白名單替換為自己的 ID：

```yaml
whitelist_tg_ids:
  - 123456789 # 換成你自己的數字 ID，不是 @username，也不是 Bot 的 ID
```

重新啟動控制台。到**你剛建立的 Bot 私聊**按「開始」或送 `/start`，讓 Bot 可以傳通知給你；本專案沒有一般聊天 Bot 的指令回覆，所以沒有歡迎訊息是正常的。白名單只有一人時，網頁登入會自動綁定該人的通知；已有登入請登出再登入。預設只推播錯誤，不是每次成功都推播。

### 取得 HTTPS 網址

試用可使用 [Cloudflare Quick Tunnel](https://developers.cloudflare.com/tunnel/get-started/quick-tunnels/)，不需要自己的網域。開啟 [cloudflared 官方下載頁](https://developers.cloudflare.com/tunnel/downloads/)。Windows 選 Windows → Executable → 64-bit，將 `cloudflared-windows-amd64.exe` 存入一個資料夾，在該資料夾另開 PowerShell，保持控制台運行並執行：

```powershell
.\cloudflared-windows-amd64.exe tunnel --url http://127.0.0.1:8080
```

Linux／macOS 依同頁安裝 `cloudflared`，保持控制台運行，另開終端機執行：

```bash
cloudflared tunnel --url http://127.0.0.1:8080
```

複製輸出的 `https://隨機名稱.trycloudflare.com`。保持這個終端機開著；Quick Tunnel 是測試用途，重建後網址會改變。長期使用改採[固定主機名稱的 Tunnel](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/get-started/create-remote-tunnel/)，將相同的本機服務設為來源。

### 設定 Telegram 開啟按鈕

1. 在 @BotFather 送 `/setmenubutton`，選擇自己的 Bot。
2. 依提示填入剛取得的 HTTPS 網址與按鈕文字，例如「開啟控制台」。[官方選單按鈕說明](https://core.telegram.org/bots/webapps#launching-mini-apps-from-the-menu-button)。
3. 回到該 Bot 的私聊，點選單按鈕，**在 Telegram 內開啟**。
4. 應直接看到和電腦相同的 Session；送第二則測試訊息確認可收到回覆。

直接把公開網址貼進一般瀏覽器不會帶 Telegram 身分；上述設定會拒絕非本機的密碼登入，這是預期行為。不要為此把 `allowed_cidrs` 改成允許全網。Tunnel 與 server 同機時沿用上述 `trusted_proxies`；跨機器代理需設定代理的精確來源 CIDR。更換 Tunnel 網址後需重新執行 `/setmenubutton`。

## 問題排解

| 現象 | 先做什麼 |
|---|---|
| 沒有出現設定精靈／靜態頁 404 | 已有 `config.yaml` 時不會出現精靈；安裝版從開始功能表啟動，便攜版從完整解壓資料夾啟動，開啟日誌的設定網址並確認檔名不是 `.yaml.txt` |
| 缺少 `bot_token` 或 `web.password` | 本機使用只需有效的網頁密碼（至少 8 字元、不可為 `change-me`）；開啟 Telegram 才需要真實 Bot Token |
| 密碼錯誤／仍要求登入 | 輸入 `web.password`，修改設定後完整退出並重啟；桌面版也需要登入 |
| `僅允許內網存取`／403 | 先在主機用 `127.0.0.1`；區網使用者需把自己的可信網段加入 `web.allowed_cidrs`，不要直接允許全網；Telegram 則確認從 Bot 選單開啟且 ID 在白名單 |
| 8080 被占用 | 關掉先前的 server 或系統匣中的桌面版；或修改 `server.port`，並一併更換瀏覽器與 Tunnel 的 port |
| `executable file not found`／找不到 CLI | 在相同使用者及環境用 `Get-Command`／`command -v` 查第 2 步的命令；修好 PATH 後重啟控制台。Cursor 需要 `cursor-agent` |
| 未登入／額度不足 | 回到同一使用者的終端機，先讓該 CLI 獨立完成一次對話；控制台不會代你登入或購買額度 |
| 找不到工作目錄 | 填主機上已存在、該使用者可存取的絕對路徑；Windows 與 WSL 路徑不可混用 |
| 模型清單沒有選項 | 模型選單最下面的「↻ 重新抓取模型清單」或 設定 → 一般 → 重新抓取，再重新開啟對話；未安裝的代理報錯可忽略，已安裝的代理報錯請查看日誌 |
| 空白頁／樣式不完整 | 前端需要連到 React、Babel、Tailwind 等 CDN；檢查網路或阻擋規則，再重新載入。這不是完整離線包 |
| Telegram 開不起來／502 | 確認主機未休眠、server 與 Tunnel 都在運作，Bot 選單仍使用目前的 HTTPS 網址 |
| Telegram 驗證失敗 | 確認 Token 屬於選單所在的 Bot、白名單是你自己的 User ID，關掉 Mini App 再從 Bot 選單重開 |
| 沒有 Telegram 推播 | 先對自己的 Bot 按開始；確認通知 ID／白名單及 `notify` 設定。正常成功回覆預設不會推播 |

查看「設定 → 系統資源與日誌 → 日誌」；若畫面打不開，在安裝版資料目錄（或便攜／server 程式資料夾）找 `logs/server.log`，或在終端機啟動純 server 查看錯誤。回報問題時附平台、代理、重現步驟與錯誤片段，遮掉 Token、密碼及私人內容。

## 從原始碼建置

需要 [Git](https://git-scm.com/downloads) 與 [Go 1.26.11 或更新版本](https://go.dev/dl/)。先確認 `git --version` 和 `go version` 可執行。

```bash
git clone https://github.com/jerry12122/Claude-Code-Mini-App
cd Claude-Code-Mini-App
```

Windows PowerShell：

```powershell
# 不必先建立 config.yaml，首次執行依第 3 步完成精靈；選擇一種建置方式
go build -o claude-miniapp.exe ./cmd/server
.\claude-miniapp.exe
```

Windows 桌面版改用：

```powershell
go build -tags production -ldflags "-H windowsgui" -o claude-miniapp-desktop.exe ./cmd/desktop
.\claude-miniapp-desktop.exe
```

Linux／macOS 純 server：

```bash
# 不必先建立 config.yaml，首次執行依第 3 步完成精靈
go build -o claude-miniapp ./cmd/server
./claude-miniapp
```

建置完成後接第 4、5 步。首次建置需下載 Go 依賴；不需要另外建置前端。macOS 沒有本專案的桌面視窗版本。

## 下次啟動與更新

安裝版與便攜桌面版沿用相同的程式內 EXE 更新，保留安裝模式與資料。重新執行 Setup 或解除安裝前，先完成工作並從系統匣選「結束」（關閉視窗只會隱藏）。桌面仍執行或檔案被鎖定時，維護會拒絕，不會強制停止程式。Setup 也會拒絕降版或覆蓋無法判定版本的既有 EXE。解除安裝保留獨立資料目錄與 WebView2 profile。

任何升級前都應完整停止程式，備份設定、資料庫與附件。便攜／server 手動更新時，沿用同一程式資料夾並更換執行檔；server 另需更新 `internal/static/` 前端檔案。保留上傳附件，不要以範例設定覆蓋自己的設定。已由新版升級的資料庫不可交給舊 EXE 使用；回退需還原對應的升級前資料庫備份。若要還原／搬遷代理本身的會話，還需要保留該代理的本機資料。更多功能見[功能詳述](features.zh-TW.md)。

### 便攜版遷移至安裝版

遷移須手動進行，Setup 不會匯入便攜版資料。不要同時執行便攜版與安裝版。

1. 完成工作，從便攜桌面版系統匣選「結束」（server 用 Ctrl+C），確認程式已停止。備份整個便攜資料夾，包含 `config.yaml`、設定中的 SQLite 資料庫（預設 `claude-miniapp.db`）、`workspace/`、`internal/static/uploads/` 與存在時的 `telegram.session`。SQLite 備份必須連同任何殘留的 `-wal` 檔保存，不可複製執行中的資料庫或丟棄 WAL；若有 `-shm` 檔也一併保留。
2. 執行 Setup，保持程式關閉。**首次啟動安裝版前**，視需要建立 `%LOCALAPPDATA%\ClaudeMiniApp\data`，將上述檔案與目錄複製進去，維持相對結構。保留原始備份；若已有安裝版資料，先另行備份，勿直接覆蓋。
3. 檢查 `config.yaml` 自訂路徑：相對路徑將以安裝版資料目錄為基準；絕對路徑仍指向原位置。依實際設定搬移資料並調整路徑。歷史附件中記錄的絕對路徑不會重寫；仍有引用時，需保留原檔與原位置。
4. 從開始功能表啟動，確認會話與附件可用後再停用便攜版。不可用舊便攜 EXE 開啟已升級的資料庫；需要回退時還原升級前備份。
