# 外掛 (Plugins)

[English](plugins.en.md) · 正體中文

外掛是一個資料夾，裡面的程式會在擁有者送出訊息後於背景執行，並把一段文字顯示在輸入框上方。
格式直接採用 Claude Code 的 [plugin](https://code.claude.com/docs/en/plugins-reference) 與
[command hook](https://code.claude.com/docs/en/hooks)，沒有 MINIAPP 專屬欄位。

只想換介面顏色的話，外掛也可以只放主題、不寫程式，見[自製主題](#自製主題)。

外掛由 MINIAPP 自己執行，不經過 agent CLI，所以 Claude、Codex、Cursor、Antigravity、Kiro ACP 會話都適用。

> **外掛擁有伺服器帳號的權限，也看得到你送出的每則訊息。** 只放入並開啟你信任的外掛。
> 已啟用的外掛沒有內容鎖定：任何能寫入 `plugins/` 的人或 agent，都能改掉它執行的程式。

## 內建外掛：語音輸入

「設定 → 外掛」最上面的「內建外掛」不在 `plugins/` 資料夾裡，程式就在 MINIAPP 內，不能單獨安裝、移除或分享。
目前只有「語音輸入」一個。它不走 hook，資料夾裡放了同名外掛也不會互相影響。

本文件其餘部分只適用於你自己放進 `plugins/` 的外掛。**這些外掛只能處理送出訊息後的事件，不能錄音、
不能在畫面加按鈕，也沒有自己的設定頁。**

- 開關只決定能不能用，不會改動其他設定。關閉時伺服器拒絕所有辨識請求，設定頁的試錄也不能用。
- 選了服務但還不能用（找不到 `agy`，或沒有 API key）時會標示「還沒設定好」，輸入框不會出現麥克風。
- 專有名詞會跟錄音一起送給辨識服務；情境句只有 OpenRouter 使用，而且不是每個模型都支援。
- 用 Antigravity 時，每段錄音各用一個 `agy` 程序和對話，在空白資料夾執行、拒絕所有授權，用完刪除對話。
- 錄音會送到哪裡、API key 怎麼存，見[隱私文件](../privacy.md#voice-input)。

## 五分鐘做一個外掛

1. 在伺服器工作目錄（`config.yaml` 所在的資料夾）建立 `plugins/hello/hooks/hooks.json`：

   ```json
   {
     "hooks": {
       "UserPromptSubmit": [
         { "hooks": [
           { "type": "command", "command": "python", "args": ["${CLAUDE_PLUGIN_ROOT}/hello.py"], "timeout": 30 }
         ] }
       ]
     }
   }
   ```

2. 建立 `plugins/hello/hello.py`：

   ```python
   import json, sys

   data = json.loads(sys.stdin.buffer.read().decode("utf-8"))
   print(json.dumps({"systemMessage": f"你送出了 {len(data['prompt'])} 個字元"}))
   ```

3. 到「設定 → 外掛」開啟 `hello`，在任一會話送出訊息，輸入框上方就會出現結果。

改檔案不必重啟，下一則訊息就生效。完整範例見 `docs/examples/plugins/english-coach/`。

## 資料夾結構

```
plugins/<名稱>/
  hooks/hooks.json              必要；只放主題時不用
  themes/<主題>.json            選填，介面主題
  .claude-plugin/plugin.json    選填，description 會顯示在設定頁
  （你的程式）
```

`<名稱>` 只能用小寫英文、數字與 `-`，最長 64 字元；不符合的資料夾會被忽略。

## 自製主題

1. 建立 `plugins/my-theme/themes/night.json`：

   ```json
   {
     "name": "夜色",
     "base": "apple",
     "dark": {
       "background": "#10131c",
       "surface": "#1a1f2c",
       "text": "#eef1f8",
       "accent": "#f2a65a"
     }
   }
   ```

2. 到「設定 → 外觀 → 風格」選「夜色」。改檔案後重新打開這一頁，或重新整理畫面，就會換成新的。

要裝別人的主題，把整個資料夾放進 `plugins/` 就好，移除就是刪掉資料夾。主題不必到「外掛」頁開啟；選用哪個主題由每個裝置各自記住。
兩個完整範例（深海、紙本）在 `docs/examples/plugins/theme-pack/`。

| 欄位 | 內容 |
|---|---|
| `name` | 設定頁顯示的名稱，最多 40 字；沒寫就用檔名 |
| `base` | 以哪個風格為底：`default`（預設）、`apple`（蘋果）、`glass`（液態玻璃）。沒寫是 `default` |
| `dark`、`light` | 深色與淺色的顏色，至少寫一個；沒寫的那個維持底下風格原本的樣子 |
| `radius` | 選填，0 到 28。卡片、視窗、輸入框用這個值，按鈕與欄位用它的六成；圓形圖示與狀態標籤不變 |
| `opacity` | 選填，0.3 到 1，只有 `glass` 能用。標題列、側欄與輸入框的不透明度 |

`dark` 和 `light` 裡可以寫的顏色，一律是 `#rrggbb`：

| 顏色 | 用在哪裡 |
|---|---|
| `background`（必填） | 整頁底色 |
| `surface`（必填） | 卡片、側欄、輸入框 |
| `text`（必填） | 文字；次要文字、框線與灰階由它和底色推算 |
| `accent`（必填） | 主要按鈕、連結與選取狀態 |
| `glow1`、`glow2`、`glow3`（選填） | 液態玻璃背景的三團光暈，依序在左上、右下、右上 |

- **看得清楚優先**：`text` 和底色的對比不到 7:1 會拒絕載入；`accent` 太亮時，按鈕底色會自動壓深、文字會自動調整。
- 深色主題的底色要夠暗，淺色的要夠亮。警告、危險、執行中等狀態色與 agent 圖示的顏色不能改，授權卡才不會認錯。
- 主題檔只會被讀成顏色與數字，不能放 CSS、圖片或程式。要改更細的地方，用「設定 → 外觀」的自訂 CSS。
- 寫錯時，「風格」下方會列出哪個檔案、哪裡不對；正在用的主題改壞了，畫面會先維持上一次正確的樣子。
- 主題檔名和資料夾一樣，只能用小寫英文、數字與 `-`。

## 執行方式

- **時機**：伺服器第一次接受訊息時，包含執行中的插話。原文立刻照常送出，不等外掛。
- **不觸發**：訪客、MCP、排程、額度自動繼續、工作室喚醒、背景轉送、Shell 指令、Telegram 會話，以及只有附件的訊息。
- **取代**：同一個聊天畫面送出下一則訊息時，上一則還沒跑完的外掛會被結束。連線中斷時也會。
- **啟動**：直接執行 `command`，不經過 shell，工作目錄是會話的工作目錄。`command` 必須是執行檔。
  工作目錄可能是別人的 repo：外掛裡要再呼叫其他程式時，先切到自己的資料夾（`os.chdir`）或用完整路徑，否則 Windows 可能執行到該目錄裡的同名檔案。
- **佔位符**：`command` 與 `args` 可用 `${CLAUDE_PLUGIN_ROOT}`（外掛資料夾）與 `${CLAUDE_PROJECT_DIR}`（會話工作目錄），同名環境變數也會設定。
- **`timeout`**：秒，預設 30，上限 120。逾時會結束整個程序樹。

### 輸入（stdin，UTF-8 JSON）

| 欄位 | 內容 |
|---|---|
| `prompt` | 送出的原文 |
| `cwd` | 會話的工作目錄 |
| `session_id` | MINIAPP 的會話 ID，不是 Claude 的 |
| `permission_mode` | 會話的權限模式 |
| `hook_event_name` | 固定 `UserPromptSubmit` |
| `transcript_path` | 固定空字串 |

### 輸出

| 結束碼與 stdout | 結果 |
|---|---|
| 0，`{"systemMessage":"..."}` | 顯示文字，最多 10,000 字元；純文字，不解析 Markdown 或 HTML |
| 0，空白、純文字或沒有 `systemMessage` | 不顯示 |
| 2，或 `{"decision":"block","reason":"..."}` | 顯示「外掛要求擋下這則訊息，但訊息已經送出」與原因 |
| 2，stdout 空白，且 stderr 含 `No such file` 或 `can't open` | 當成找不到程式檔：不顯示，只寫日誌 |
| 其他結束碼、逾時、無法啟動、無效 JSON | 不顯示，只寫日誌 |

面板只依行首調整排版，文字照原樣顯示：

- `• ` 或 `- ` 開頭的行排成條列；`• 文法：說明` 會把前面 8 個字以內的標籤對齊成一欄。
- 緊接在條列上方的單行文字會放大，適合放結論。

stdout 與 stderr 各保留前 64 KiB。結果只送到送出訊息的那個畫面，不存進對話，也不會給模型看到。

## 與 Claude Code 的差異

| | Claude Code | MINIAPP |
|---|---|---|
| 執行時機 | 預設先跑完 hook 才送給模型 | 訊息已送出，在背景執行 |
| 擋下或改寫訊息 | 可以 | 不行，不能拿來做安全檢查 |
| 純文字輸出、`additionalContext` | 加進模型的脈絡 | 忽略 |
| 事件 | 多種 | 只有 `UserPromptSubmit` |
| hook 類型 | `command`、`http` 等 | 只有 `command`，而且必須有 `args` |
| `plugin.json` 的 `hooks` 欄位 | 支援 | 不支援，請放 `hooks/hooks.json` |
| `${CLAUDE_PLUGIN_DATA}`、`${user_config.*}` | 支援 | 不支援 |
| mod（`hooks.json` 的 `modules`） | 支援 | 不支援，它需要在 Claude Code 引擎內執行 |

用到不支援的部分時，設定頁會逐項列出；沒有任何可執行 hook 的外掛不能開啟。

**同一個外掛只裝一邊。** Claude 會話底層就是 `claude` CLI，如果 Claude Code 也裝了同一個外掛，每則訊息會執行兩次。
外掛裡若要呼叫 `claude -p`，請加 `--setting-sources ""`，避免又觸發使用者自己安裝的外掛。

## 除錯

- 執行失敗會在「設定 → 系統資源與日誌」留下一筆 `[plugins] 執行失敗`，含外掛名稱與原因。日誌不記錄訊息內容與外掛的輸出。
- 直接在外掛資料夾測試：

  ```
  echo {"prompt":"hello world"} | python hello.py
  ```

  這是命令提示字元的寫法。PowerShell、macOS 與 Linux 要加引號：`echo '{"prompt":"hello world"}' | python hello.py`。

- 用 `claude plugin validate <資料夾>` 檢查格式。

## 程式位置

`internal/plugins`（讀取與執行；主題在 `theme.go`）、`internal/static/js/core/skin.js`（套用主題）、`internal/ws/conn_plugins.go`（觸發）、`internal/api/plugins.go`（設定 API）、
`internal/static/js/chat/PluginPanel.js`（面板）。設計理由見 Spectra change `claude-hook-plugins`。
