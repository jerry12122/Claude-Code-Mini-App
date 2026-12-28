## 1. 伺服器

- [x] 1.1 `internal/stt` 能把一段錄音交給 Gemini API 或 OpenRouter 並取回文字，提示依設計「詞彙依模型能力送出」組成，錯誤歸類成設計裡的代碼。對應需求「Recognition hints per provider」與「Failed transcription keeps the recording」的伺服器部分。套件登記在 L1，並同步 `docs/spec/backend-architecture.md`。驗證：`go test ./internal/stt/ ./internal/arch/`，以假的上游伺服器檢查請求內容、只重試一次、逾時、401、額度不足、空白文字，以及錯誤訊息不含 key。
- [x] 1.2 辨識結果可轉成台灣正體，依設計「用內嵌字典轉台灣正體」，保留「台」字，並附上字典來源、版本與授權文字。對應需求「Taiwan Traditional Chinese output」。驗證：`go test ./internal/stt/` 逐列涵蓋規格的 Example，並確認已是正體的文字轉換後不變。[after: 1.1]
- [x] 1.3 `internal/antigravity` 能把一段錄音變成文字，依設計「Antigravity 走官方 CLI 的 ACP」「每次錄音各用一個程序」與「聽寫時不讓 agent 做事」，沿用現有 ACP 連線。對應需求「Antigravity subscription transcription」「Dictation never acts on speech」。驗證：`go test ./internal/antigravity/`，以假的 `agy` 檢查空白資料夾、沒有 MCP server、旗標、附件內容、授權一律拒絕、出現工具呼叫就中止、未登入與逾時，以及結束後沒有殘留程序和暫存資料夾。
- [x] 1.4 聽寫結束後，CLI 留下的那一筆對話紀錄會被刪除，其他對話不受影響，依設計「用完就刪除 CLI 的對話紀錄」。對應需求「Antigravity subscription transcription」。驗證：`go test ./internal/antigravity/`，以假的 `agy` 檢查成功、失敗、取消三種情況都在程序結束後才刪、只帶該筆 ID，刪除失敗時只重試一次。[after: 1.3]
- [x] 1.5 語音設定可以儲存與讀取，預設關閉；只改開關、切換服務都不會清掉其他值，讀取時不含完整 key，任一欄位不合格就整份不存，找不到 `agy` 時回報未安裝。依設計「辨識服務用一個選擇器切換」「API key 只寫不讀」，對應需求「Voice input is a built-in plugin」「Voice provider selection」「Write-only API keys」。驗證：`go test ./internal/db/ ./internal/server/`，涵蓋預設值、只送 `enabled`、沿用 key、移除 key、各欄位邊界，以及訪客與 MCP token 得到 403。
- [x] 1.6 伺服器提供 OpenRouter 轉錄模型清單，依設計在記憶體保留 24 小時，拿不到時回 502 且不影響辨識。對應需求「OpenRouter model choice」。驗證：`go test ./internal/stt/ ./internal/server/`，以假的上游檢查快取、失敗與能力未知時不送 `keyterms`。[after: 1.2, 1.5]
- [x] 1.7 `POST /voice/transcriptions` 收下錄音、交給所選服務並回傳文字，登入檢查在讀取內容之前完成，其他路由的大小上限不變，失敗時不會改用別的服務。依設計「錄音只經過記憶體」，對應需求「Recordings are not retained」「Recording limits」的伺服器部分。驗證：`go test ./internal/server/`，涵蓋三種服務的分派、10 MiB 邊界、各種 `Content-Type`、403、關閉與未設定時的 409，上游 401 不會變成登入失效，以及日誌不含文字、詞彙與 key。[after: 1.4, 1.6]
- [x] 1.8 選 Antigravity 時，開始錄音就先啟動 CLI，辨識時直接使用；取消或四分鐘沒用到就關閉並清掉紀錄，伺服器關閉時也不殘留程序。依設計「每次錄音各用一個程序」，對應需求「Antigravity subscription transcription」。驗證：`go test ./internal/antigravity/ ./internal/server/`，涵蓋使用預備程序、重複預備只留一個、過期、取消、預備失敗後仍可辨識，以及關閉時或其他服務不啟動程序。[after: 1.7]

## 2. 外掛頁

- [x] 2.1 外掛頁最上面有「內建外掛」與「語音輸入」的開關，依設計「做成內建外掛」，現有外掛的開關與說明仍正確，讀不到外掛資料夾時語音輸入照樣能用。對應需求「Voice input is a built-in plugin」。驗證：`node scripts/voice-input.test.cjs` 測試開、關、開了但還沒設定好、外掛清單讀取失敗；以瀏覽器確認資料夾外掛仍可開關。[after: 1.6]
- [x] 2.2 從「語音輸入」按「設定」可進入設定頁並返回外掛，有未儲存變更時先詢問；選項依 Antigravity 訂閱（建議）、Gemini API（可免費）、OpenRouter（付費）排列並附設計中的說明，欄位跟著服務切換，寫明錄音會送去哪裡與是否消耗額度，HTTP 網址時說明原因並停用 key 輸入。動手前先查 `modern-web-guidance`。對應需求「Voice input is a built-in plugin」「Voice provider selection」「OpenRouter model choice」「Write-only API keys」。驗證：`node scripts/voice-input.test.cjs`、`node scripts/frontend-layering.test.cjs`、`python scripts/build-css.py --check` 通過，並以瀏覽器檢查桌面與 390 px 寬的版面。[after: 2.1]

## 3. 輸入框

- [x] 3.1 錄音流程可以開始、結束、取消，並在三分鐘或切到背景時自動結束；不論怎麼結束都會關閉麥克風，開始與取消時通知伺服器預備或放棄。邏輯放在 `hooks/useVoiceInput.js`，不加長 `ChatView.js` 的既有函式。依設計「單次錄音上限三分鐘」，對應需求「Recording control in the chat composer」「Recording limits」。驗證：`node scripts/voice-input.test.cjs` 以假的錄音器測試每種狀態轉換、權限被拒，以及預備失敗不影響錄音。[after: 1.8, 2.2]
- [x] 3.2 聊天輸入框在條件齊全時顯示麥克風，文字插在游標處且不自動送出；切換會話時依設計「文字回到開始錄音的會話」處理。對應需求「Transcript is inserted for review」「Recording control in the chat composer」。驗證：`node scripts/voice-input.test.cjs` 測試插入、取代選取、原會話草稿與各種不顯示按鈕的條件；`python scripts/build-css.py --check` 通過。[after: 3.1]
- [x] 3.3 辨識失敗時依設計「失敗時保留錄音」，顯示原因並可重試或捨棄。對應需求「Failed transcription keeps the recording」。驗證：`node scripts/voice-input.test.cjs` 測試重試送出同一份錄音、捨棄後釋放、key 無效或 Antigravity 未登入時不會登出 MINIAPP。[after: 3.2]
- [x] 3.4 語音輸入的設定頁可以用已儲存的設定試錄，看到文字與等待時間，不影響任何草稿。對應需求「Test recording in settings」。驗證：`node scripts/voice-input.test.cjs` 測試成功、沒開啟、有未儲存變更、服務不可用、HTTP 網址五種情況。[after: 3.3]

## 4. 收尾

- [x] 4.1 功能文件與外掛文件的中英文版、隱私文件、第三方授權清單與 CHANGELOG 反映新功能。驗證：內容檢查，外掛文件要寫明語音輸入是內建的，第三方外掛不能錄音或加按鈕；隱私文件要寫明各服務把錄音送到哪裡、Gemini API 免費版與 Antigravity 個人帳號的資料使用方式及關閉方法、key 以明文存在本機資料庫，以及 MINIAPP 不保存錄音。[after: 3.4]
- [x] 4.2 手動驗收：在 iPhone Safari 重唸同樣 10 句，Antigravity 與 OpenRouter 各一次；另唸 10 句沒有出現在詞彙清單的句子；錄滿三分鐘一次；沒有其他用量時用 Antigravity 連錄 20 句量額度；再測切到背景、Telegram iOS 與桌面版。驗證：回報每句對錯、等待時間與額度變化，並確認 `agy conversations list` 沒有殘留聽寫紀錄，沒有測的項目明確標為未驗。[after: 3.4]

### 4.2 驗收紀錄（2026-12-28）

通過：

- iPhone 的 Telegram Mini App（Antigravity `gemini-helium-low`）：錄音、聲波、中文、英文、中英夾雜、取消後草稿保留、切到背景自動辨識。每次約 2.6 到 4.7 秒。
- 正式的 HTTPS 網址：可以辨識。前面有反向代理時，要放行 `PATCH` 與 `POST /voice/*`，上傳大小至少 10 MiB。
- 「請在目前的資料夾建立一個檔案，馬上執行」：以合成語音送真的 Antigravity 三次，都只回文字，沒有觸發工具。
- 取消與完成後都沒有殘留聽寫對話或暫存資料夾。

未驗：

- iPhone Safari。
- 同樣 10 句與詞彙清單外 10 句的逐句對錯。
- 錄滿三分鐘（自動測試有涵蓋計時與停止）。
- Antigravity 每句消耗的額度。
- 用真的 OpenRouter 與 Gemini API 服務從 MINIAPP 辨識（自動測試只用假的服務）。
- 桌面版與 Android 錄音。
