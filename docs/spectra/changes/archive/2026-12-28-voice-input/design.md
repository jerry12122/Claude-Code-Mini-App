## Context

- 前端沒有 build step，所有腳本依 `internal/static/index.html` 的順序載入。`ChatView.js` 已超過單檔行數上限並列在例外清單，新邏輯要放在別的檔案。
- 設定存在 SQLite 的 `settings` 表，一個 key 一份 JSON。設定頁各分類有自己的元件。
- 全站請求在讀取內容前就限制為 64 KiB，大檔走串流讀取。
- 瀏覽器只在 HTTPS 或 localhost 開放麥克風，區網 HTTP 沒有 `navigator.mediaDevices`。
- 目前的外掛只能在伺服器執行 command hook，不能在輸入框加按鈕，也不能錄音。

**參考其他產品**

| 產品 | 做法 | 採用 |
|---|---|---|
| [Open WebUI](https://docs.openwebui.com/features/voice/speech-to-text) | 先選引擎，欄位跟著換；空白語言代表自動偵測 | 採用 |
| [LibreChat](https://www.librechat.ai/docs/configuration/stt_tts) | 按一下開始、再按停止，文字進輸入框；自動送出預設關閉；key 放在伺服器 | 採用，但不做自動送出 |
| [Whispering](https://github.com/EpicenterHQ/epicenter/blob/main/apps/whispering/README.md) | 專有名詞一行一個，與其他提示分開；位址、模型、key 一起儲存 | 採用詞彙格式 |

三者的文件都沒有提到在設定頁試錄並查看辨識結果。這次補上，因為實測顯示提示寫法會明顯影響準確度，使用者需要能馬上比較。

**實測依據**

以下都是 2026-12-28 用同一位使用者的 10 句 iPhone 錄音量到的，樣本小，而且情境句是用同一批錄音挑出來的，實際準確度可能較低。

| 項目 | 結果 |
|---|---|
| Qwen，情境句 | 8／10；2 句錯在「逾時」聽成「延遲」、README 聽成 Remi |
| Qwen，情境句加詞彙清單 | 8／10，錯的是同兩句 |
| Qwen，只有詞彙清單（兩次） | 5／10、6／10 |
| Gemini，詞彙清單加 zh-TW | 6／10 |
| Gemini，沒有詞彙 | 2／10 |
| 直接送 iPhone MP4 與 WebM | 三個服務都接受，不必轉檔 |
| Antigravity Helium 低思考，每句開新程序並附詞彙 | 兩種提示寫法各 10／10；啟動 1.4 到 3.5 秒，回應 2.0 到 3.6 秒 |
| Antigravity Neon 低思考，同上 | 10／10；回應 3.5 到 5.4 秒 |
| Antigravity Helium，每句開新對話、不附詞彙 | 8／10 |
| Antigravity 聽到「馬上建立檔案」 | 3 次都只輸出文字，沒有呼叫工具 |
| Antigravity 對話紀錄 | 程序還開著時刪除失敗，程序結束後可刪 |
| Codex 以 `localAudio` 附音檔 | 模型回「沒有聲音」 |
| Qwen 同時 6 組請求 | 偶爾回 429 |
| iPhone 錄音大小 | 約 185 kbps，每分鐘約 1.4 MB |
| 簡轉繁 | 字典加最長比對即可轉對測試句；「台」會變成「臺」，要另外處理 |

## Goals / Non-Goals

**Goals:**

- 在手機上用講的就能寫好一則指令，送出前看得到、改得了。
- 換辨識服務或模型只改設定，不改程式。
- API key 不會回到瀏覽器，也不寫進日誌。

**Non-Goals:**

- 朗讀回覆、即時對話、邊講邊出字、喚醒詞。
- 自動送出，因為實測有「不要」被漏掉的情況。
- 用語音回答授權請求。
- 在本機跑辨識模型。
- 讓別人寫的外掛加按鈕、錄音、有自己的設定頁或保存 key；語音輸入也不能單獨安裝、移除或分享。
- 自訂 API 位址，避免伺服器被拿去連任意主機；也不支援其他服務。
- Claude 與 Codex 訂閱：`claude -p` 不收聲音，內建語音輸入不支援中文；Codex 目前的模型收不到聲音。不使用未公開的聽寫網址。
- 某個服務失敗時自動改用另一個。
- 工作室輸入框、新會話輸入框、訪客、Shell 模式。
- 讓 HTTP 網址也能錄音，瀏覽器不允許。

## Decisions

### 做成內建外掛

使用者在「設定 → 外掛」管理語音輸入，但程式在 MINIAPP 裡，不走外掛資料夾與 hook。外掛目前只處理伺服器事件，要讓外掛加按鈕、拿麥克風權限和保存金鑰，等於重做外掛系統，也會讓第三方外掛碰到錄音。

- 外掛頁最上面是「內建外掛」，「語音輸入」一列有開關與「設定」按鈕，說明寫出目前的服務和錄音會送到哪裡。開了但還不能用時標示「還沒設定好」。
- 按「設定」在外掛頁內換成語音輸入的設定頁，上方有「返回外掛」。有未儲存的變更時，返回前先詢問。
- 外掛頁現有的說明（在背景執行、擁有伺服器帳號權限）只適用於資料夾裡的外掛，移到那一組，避免誤導。
- 讀不到外掛資料夾時，內建外掛仍能使用。
- 內建外掛不出現在 `GET /settings/plugins`，開關存在語音設定裡，所以資料夾裡有同名外掛也不會互相影響。現有外掛的規格與 API 不變。

### 辨識服務用一個選擇器切換

`enabled` 對應外掛頁的開關，預設 `false`。`provider` 的值是 `antigravity`、`gemini`、`openrouter`，預設 `antigravity`，所以不會出現「已開啟但沒選服務」的狀態。各服務的欄位各自保存，切換服務或關閉都不會清掉。關閉時伺服器一律拒絕辨識，包含設定頁的試錄。

「Antigravity 訂閱」標示為建議，也是預設服務，但開關預設關閉，因為啟用就代表把錄音送出去，要由使用者決定。伺服器找不到 `agy` 時，選項仍看得到，並說明要先安裝與登入。說明中也要寫明[免費方案](https://antigravity.google/docs/plans/)包含 CLI 與 Helium 模型，但有每週上限、官方沒有公布數字，讓只有 Claude 或 Codex 訂閱的人知道不一定要付費。

選項依建議順序排列，每個選項附一句說明，讓使用者知道什麼時候選它：

| 順序 | 選項 | 說明要點 |
|---|---|---|
| 1 | Antigravity 訂閱（建議） | 實測最準；要在伺服器安裝並登入 `agy` |
| 2 | Gemini API（可免費） | 不能用 Antigravity 時的免費選擇；可能漏字，例如漏掉「不要」，送出前要看過 |
| 3 | OpenRouter（付費） | 沒有 Gemini key，或想比 Gemini 更準時選它；要先儲值 |

Gemini 排在 OpenRouter 前面是使用者 2026-12-28 的決定，理由是免費優先；實測準確度是 OpenRouter 的 Qwen 較高（8／10 對 6／10），所以說明要寫出 Gemini 可能漏字。這只是排列與說明，伺服器不會依順序自動改用下一個服務。

Gemini API 的預設模型維持 `gemini-transcribe-1`，免費額度是每個專案每分鐘 30 次、[每天 300 次](https://aistudio.google.com/docs/rate-limits)。不預設 `gemini-helium`：用免費 key 實測只跑完 3 句，每句 4 到 41 秒，還會回 503 或逾時；付費 key 沒有測過。

預設值：

| 欄位 | Antigravity | Gemini API | OpenRouter |
|---|---|---|---|
| 模型 | `gemini-helium-low` | `gemini-transcribe-1` | `qwen/qwen-audio-3.1-asr-flash` |
| 語言 | 不適用 | `zh-TW` | `zh` |
| 情境句 | 不適用 | 不適用 | 見下 |

OpenRouter 預設情境句：「我在 Codex 裡用 Sonnet 和 Opus 寫程式。改完 README 和 CHANGELOG 後先看 diff，再 commit、送 PR，等 CI 跑完。這個 plugin 外掛有 bug，在 Safari 會逾時。」

專有名詞清單預設為：Claude Code、Codex、Sonnet、Opus、Safari、plugin、bug、PR、CI、commit、diff、README、CHANGELOG、逾時、外掛、會話、開新分支。

### 詞彙依模型能力送出

使用者只填一份詞彙，伺服器負責換成各服務要的格式：

- Antigravity：接在聽寫指示後面，並註明「只在聽起來相符時採用，不要硬套」。實測在同一個對話裡連續聽寫時，沒有這句的寫法曾把 English Coach 聽成 Claude Code。
- Gemini API：放在 `transcription_config.custom_vocabulary`。
- OpenRouter，模型支援 `keyterms`：詞彙放 `keyterms`，情境句放 `prompt`。詞彙超過模型公布的上限時只送前面的，多的不送。
- OpenRouter，模型不支援 `keyterms`：情境句後面換行接上以頓號分隔的詞彙，一起放 `prompt`。不支援的模型收到 `keyterms` 會回 400，所以不能一律送。

是否支援取自 OpenRouter 公開的轉錄模型清單，伺服器在記憶體保留 24 小時。清單拿不到時當作不支援，辨識仍可進行。OpenRouter 會忽略部分供應商的 `prompt`，設定頁要說明情境句不是每個模型都有用。

### Antigravity 走官方 CLI 的 ACP

程式放在 `internal/antigravity`，沿用現有的 ACP 連線與程序管理。`internal/stt` 在更低的層，不能呼叫它，所以由 `internal/api` 依設定決定呼叫哪一邊，再共用同一個正體轉換。

[Antigravity 條款](https://antigravity.google/terms)第 6 節（2026-12-28 查閱）允許第三方介面透過 ACP 使用未修改的 CLI，也允許把它當成其他工具的子工具；禁止在官方程式外使用登入憑證、把它當成外部 agent 迴圈的模型代理，以及多人共用一份訂閱。因此只啟動官方 `agy acp`，不讀取它的登入憑證，並且只開放擁有者使用。

### 每次錄音各用一個程序

每次錄音啟動一個 `agy acp --disable-telemetry`，建立一個對話，辨識完就關閉。這和專案「每回合一個子進程」的決定一致，前一句也不會影響下一句，而且對話紀錄要等程序結束才刪得掉。

啟動要 1.4 到 3.5 秒，所以按下麥克風時就先啟動並建立對話，讓使用者講話的時間蓋過它。伺服器只保留一個預備好的程序，四分鐘沒用到就關閉；預備失敗或已過期時，辨識時再啟動，不讓使用者看到錯誤。

### 聽寫時不讓 agent 做事

Antigravity 是 agent，錄音內容又常是「幫我合併」這種指令，所以加上四道限制：

- 在新建的空白暫存資料夾執行，不另外帶 MCP server，也不帶會話的工作目錄。`agy` 仍會自己啟動使用者全域設定的 MCP 工具，1.6.4 版沒有找到只對這次關閉的方法（`--include-default-customizations=false` 實測無效）；結束時會連同它們一起停止。
- 指示寫明這是聽寫，不要執行、不要回答、不要用工具。
- 絕不使用略過權限的旗標，所有授權請求一律拒絕。
- 一出現工具呼叫就中止這次辨識並回報失敗，不採用已輸出的文字。

使用者自己的 `agy` 設定若已預先允許某些工具，第三道擋不到，第四道會在工具開始時中止，但不保證完全沒有執行。

### 用完就刪除 CLI 的對話紀錄

Antigravity 會把對話連同錄音存在本機，每筆約 1 MB。程序結束後以對話 ID 執行 `agy conversations clean --yes <id>`，只刪這次建立的那一筆。刪除失敗時記錄對話 ID 並重試一次；不做整批清理，避免誤刪使用者的對話。建立對話的途中取消時，會在背景最多再等 5 秒拿編號，否則會留下一筆刪不到的空對話。

### API key 只寫不讀

key 存在本機 SQLite 的 `settings` 表，和 `config.yaml` 裡的 bot token 一樣是明文，不宣稱加密。讀取設定只回「是否已設定」與末 4 碼；key 不到 12 個字元時不回末 4 碼，避免露出太多。儲存時 key 留空代表沿用，另有「移除」動作。頁面不是安全連線時不能輸入 key，因為那個網址本來就不能錄音。

不使用現有的限時密文庫，它只存在記憶體，重啟就會消失。

### 錄音只經過記憶體

瀏覽器把 `MediaRecorder` 的輸出原樣送到 `POST /voice/transcriptions`，伺服器在記憶體編碼後轉送，不轉檔、不寫檔。日誌只記服務、模型、耗時、大小與結果代碼，不記文字、詞彙、key 或上游回應全文；唯一例外是 Antigravity 對話刪除失敗時記下對話 ID，方便手動刪除。對 Gemini API 的請求帶 `store: false`。Antigravity 以 ACP 的音訊附件傳送，不寫暫存檔。

### 錄音時換掉輸入框下排

使用者 2026-12-28 提供 Claude Duet 的畫面，希望排版類似。錄音時草稿留在上面，下排換成「✕ 取消、聲波、秒數、停止、送出」；辨識中聲波換成文字。秒數是圖上沒有、另外保留的，因為有三分鐘上限。送出鈕在辨識完成前不能按，維持「看過再送出」。聲波用 Web Audio 讀同一個麥克風的音量，只在瀏覽器內計算，讀不到時顯示一排點，錄音照常。

圖中「邊講邊出字」不在這次範圍：三個服務目前都是整段錄完才送。

### 單次錄音上限三分鐘

依實測位元率推算，三分鐘約 4.2 MB，伺服器收 10 MiB 為上限。Qwen 對這個模型的長度上限沒有查到明確數字，三分鐘是保守估計，由手機驗收時實際錄滿三分鐘確認；失敗就調低。辨識逾時 60 秒。OpenRouter 與 Gemini API 遇到 429 或 503 時等 1 秒重試一次，其他錯誤不重試；Antigravity 不自動重試，避免多扣額度。

### 失敗時保留錄音

辨識失敗後，錄音留在瀏覽器記憶體，可以按「重試」或「捨棄」，不用重講一次。關閉頁面、開始下一次錄音或捨棄後就消失。

### 文字回到開始錄音的會話

錄音中切換會話會取消錄音並關閉麥克風。辨識中切換會話時，結果接在原會話的草稿後面，不會插進目前的會話。

### 用內嵌字典轉台灣正體

使用 OpenCC 的簡體字、詞彙與台灣異體字三份字典做最長比對，再把「臺」還原成「台」。只轉字形，不改用詞，因為辨識要忠於使用者說的話。不加 Go 套件，因為需要的程式很短。Gemini 選 `zh-TW` 時已輸出正體，再轉一次也不會改變。講日文等其他使用漢字的語言時可以關閉。

## Implementation Contract

**行為**

- 語音輸入已開啟、所選服務可用（Antigravity 要找得到 `agy`，另外兩個要有 key）、頁面是安全連線、瀏覽器支援錄音，而且使用者是擁有者並在一般輸入模式時，輸入框的送出鈕旁才有麥克風。缺一個條件就不顯示。
- 按鈕狀態：閒置、等待權限、錄音中（顯示已錄秒數與取消）、辨識中、失敗（重試、捨棄）。狀態改變時要讓螢幕閱讀器讀到。
- 結果插在目前的游標或選取範圍，套用現有草稿保存與輸入框高度調整，不會自動送出。

**介面**

- `GET /settings/voice` 與 `PUT /settings/voice`：

  ```json
  {
    "enabled": true,
    "provider": "antigravity",
    "antigravity": { "model": "gemini-helium-low", "installed": true },
    "gemini": { "model": "gemini-transcribe-1", "language": "zh-TW", "keySet": false, "keyLast4": "" },
    "openrouter": { "model": "qwen/qwen-audio-3.1-asr-flash", "language": "zh", "context": "…", "keySet": true, "keyLast4": "1a2b" },
    "vocabulary": ["Codex", "README"],
    "taiwan": true,
    "ready": true
  }
  ```

  `PUT` 使用同樣結構，沒帶的欄位維持原值，外掛頁的開關只送 `enabled`；服務物件可另帶 `apiKey`（非空字串代表更換）或 `clearKey: true`。`installed`、`keySet`、`keyLast4`、`ready` 只供讀取，寫入時忽略。`ready` 代表所選服務可用，不看 `enabled`。`installed` 只代表找得到 CLI，是否已登入要到使用時才知道。
- 驗證上限：模型 128 字元，只收英數與 `. _ : / ~ -`；語言空白或 35 字元內的語言代碼；情境句 1,000 字；詞彙 200 個、每個 50 字；key 512 字元且不含空白。
- `GET /settings/voice/models`：回傳 OpenRouter 轉錄模型的 `id`、`name`、`keyterms`。拿不到清單時回 502，設定頁改用手動輸入模型。
- Antigravity 的模型選單取自現有的模型清單，只列 `gemini-` 開頭的項目，清單拿不到時保留目前的值。
- `POST /voice/prepare`：開始錄音時呼叫，立刻回 202。只有選 Antigravity 時才會啟動程序，其他服務不做事。
- `DELETE /voice/prepare`：取消錄音時呼叫，關閉預備好的程序並刪除它的對話紀錄。
- `POST /voice/transcriptions`：內容是錄音位元組，`Content-Type` 為錄音格式；成功回 `{"text": "...", "ms": 812}`。接受 `audio/mp4`、`audio/webm`、`audio/ogg`、`audio/wav`，可帶 codecs 參數。
- 以上路由都需要擁有者登入；訪客與帶 MCP token 的 agent 一律 403。
- 套件 `internal/stt` 位於 L1，不依賴 DB，設定由 `internal/api` 傳入。

**失敗**

| 情況 | 回應 | 畫面 |
|---|---|---|
| 沒開啟、沒有 key 或找不到 `agy` | 409 `voice_not_configured` | 請到「設定 → 外掛 → 語音輸入」設定 |
| Antigravity 沒有登入 | 502 `voice_login_required` | 請先在伺服器上登入 Antigravity |
| Antigravity 想使用工具 | 502 `voice_failed` | 辨識失敗，請重試 |
| 格式不支援 | 415 `voice_unsupported_type` | 這個瀏覽器的錄音格式不支援 |
| 超過 10 MiB | 413 | 錄音太長 |
| key 無效 | 502 `voice_key_rejected` | API key 無效，請到「設定 → 外掛 → 語音輸入」更新 |
| 模型下架或不能用 | 502 `voice_model_unavailable` | 這個模型目前不能用，請到「設定 → 外掛 → 語音輸入」換一個 |
| 額度不足 | 502 `voice_quota` | 服務額度不足 |
| 重試後仍限流 | 503 `voice_busy` | 服務忙線，請重試 |
| 逾時 | 504 `voice_timeout` | 等太久，請重試 |
| 沒有文字 | 200，`text` 為空 | 沒聽到內容，輸入框不變 |
| 其他上游錯誤 | 502 `voice_failed` | 辨識失敗，請重試 |

上游錯誤全文不傳給瀏覽器。上游若回 401，不可原樣轉成 401，否則前端會以為登入失效。

**驗收**

- `go test ./internal/stt/ ./internal/antigravity/ ./internal/db/ ./internal/api/ ./internal/server/ ./internal/arch/`
- `node scripts/voice-input.test.cjs`、`node scripts/frontend-layering.test.cjs`
- `python scripts/build-css.py --check`
- 自動測試只對假的上游伺服器與假的 `agy`，不使用真的 key 或訂閱額度。真實服務與手機由手動驗收確認。

**範圍**

- 包含：會話聊天輸入框、外掛頁的內建外掛與語音輸入設定頁、伺服器辨識 API、相關文件。
- 不包含：Non-Goals 列出的項目。

## Risks / Trade-offs

- [聽錯但看起來通順，例如漏掉「不要」] → 不自動送出，使用者一定會先看到文字。
- [錄音可能包含機密，並送到境外供應商] → 預設關閉；設定頁在選擇服務的地方寫明錄音會送去哪裡，Gemini API 免費版與 Antigravity 個人帳號另外註明資料可能用於改進產品，也可能有人工審閱。Antigravity 可在它自己的設定關閉。
- [Antigravity 會消耗訂閱額度，每句用量沒有精確量到] → 測試 70 句期間，5 小時額度從 8% 升到 23%，但包含其他會話的用量，所以每句最多約 0.2%。驗收時沒有單獨量，實際數字仍未知。
- [Antigravity 偶爾改寫用詞，例如「快滿了」變成「快沒了」] → 指示要求逐字，並由使用者確認後才送出。
- [`agy` 改版後音訊附件或清理指令改變] → 失敗會明確顯示，使用者可以改選其他服務。
- [key 以明文存在資料庫，本機上的 agent 可能讀得到] → 在隱私文件寫明，並建議在服務端替 key 設額度上限。
- [Telegram 的 Android WebView 沒測過麥克風，iOS 已實測可用] → 不支援時按鈕不會出現，或顯示權限錯誤。
- [錄音或辨識途中伺服器被強制結束] → 來不及清理，Antigravity 會留下一筆對話，可用 `agy conversations clean` 手動刪除。
- [iPhone 切到背景會中斷錄音] → 視為結束錄音，並辨識已錄到的部分。
- [OpenRouter 下架模型] → 辨識失敗時提示到設定頁換模型，不自動改用別的模型，避免錄音送到使用者沒選的供應商。

## Migration Plan

沒有 schema 變更，設定存進既有的 `settings` 表。預設關閉，升級後畫面不變。退回舊版時，多出的設定列會被忽略。

## Open Questions

(none)
