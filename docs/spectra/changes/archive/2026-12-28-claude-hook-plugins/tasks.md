## 1. 外掛讀取與執行

- [x] 1.1 完成 Plugin discovery 與 Unsupported plugin parts are reported：新套件 `internal/plugins`（登記為 L2 並寫進 `docs/spec/backend-architecture.md`；開子程序沿用 `internal/shell` 的 `RunDirect`，不列入 `execAllowed`）讀取 `plugins/`，回傳每個外掛的名稱、說明、可執行的 hook 與不支援項目；沒有資料夾時回空清單，單一外掛損壞不影響其他外掛。依設計「採用 command hook 協議而不是自訂格式或 mod」與「只支援 exec 形式並明列不支援的部分」。驗證：`go test ./internal/plugins ./internal/arch` 涵蓋規格分類表的每一列。
- [x] 1.2 完成 Claude Code compatible hook execution 與 Hook output handling 的結果判讀：執行單一 hook，stdin、環境變數、工作目錄、逾時、取消與輸出上限都符合設計的執行約定，並把結果分成「顯示、已送出提醒、不顯示、失敗」。驗證：`go test ./internal/plugins` 以測試執行檔本身當作假 hook，涵蓋輸出對應表每一列、含引號換行與中文的 prompt、逾時後子程序也結束。[after: 1.1]

## 2. 開關與 API

- [x] 2.1 完成 Owner controls plugin activation 的儲存：依設計「啟用狀態存在資料庫且預設關閉」，`internal/db` 可讀取與更新單一外掛的啟用狀態，未存過時全部關閉，同時更新兩個外掛不會互相蓋掉。驗證：`go test ./internal/db` 的新增測試，含重新開啟資料庫後狀態仍在。
- [x] 2.2 完成 Owner controls plugin activation 的 HTTP 介面：`GET /settings/plugins` 與 `PUT /settings/plugins/:name` 回傳設計指定的形狀，訪客被拒絕，未知名稱回 404，啟用不可執行的外掛回 400。驗證：`go test ./internal/server` 的新增測試涵蓋這四種情況。[after: 1.1, 2.1]

## 3. 送出訊息時觸發

- [x] 3.1 完成 Plugins run once after an owner message is accepted：依設計「由 MINIAPP 自己執行外掛」與「訊息首次被接受後才在背景執行」，一般送出、插話、插話改排隊三條路徑在首次接受時各觸發一次，並以 `plugin_message` 只回給送出的連線；新訊息與連線關閉會取消未完成的執行。驗證：`go test -race ./internal/ws` 的新增測試涵蓋三條路徑、重送同一 `request_id`、訪客、MCP、排程、工作室喚醒、Telegram 會話、慢外掛不延後接受回覆，以及取消後不送結果。[after: 1.2, 2.1]

## 4. 畫面

- [x] 4.1 完成 Plugin result panel：輸入框上方顯示最近一則訊息的外掛結果，純文字、可選取、可關閉、過長時在面板內捲動，送出新訊息時清空；判斷邏輯放在 `hooks/pluginMessages.js`，畫面放在 `chat/PluginPanel.js`。驗證：`node --test scripts/plugin-messages.test.cjs` 涵蓋舊結果忽略、多個外掛、關閉與清空，以及標記文字不被解析；`node scripts/frontend-layering.test.cjs` 與 `python scripts/build-css.py --check` 通過；在 390px 寬的畫面確認鍵盤開啟時輸入框仍看得到。[after: 3.1]
- [x] 4.2 設定頁新增「外掛」：擁有者看得到資料夾位置、每個外掛的說明、開關與不支援項目；不可執行的外掛不能開啟；頁面寫明外掛有伺服器帳號權限、看得到每則送出的訊息、不能擋下訊息。驗證：以一個可執行、一個不可執行的外掛實際操作開關並重新整理，狀態一致；`node scripts/frontend-layering.test.cjs` 與 `python scripts/build-css.py --check` 通過。[after: 2.2, 4.1]

## 5. 範例與文件

- [x] 5.1 完成 English coach example plugin：`docs/examples/plugins/english-coach` 可直接複製到 `plugins/` 使用，符合規格的過濾表，結果含原因、建議單字的中文意思與改好的句子，沒有問題時不輸出，指示詞可在 `instruction.txt` 修改。驗證：`python docs/examples/plugins/english-coach/test_coach.py` 以假的模型呼叫檢查過濾表與輸出 JSON；`claude plugin validate docs/examples/plugins/english-coach` 通過；以 `i wanna build a shit` 實際執行一次並記錄秒數。
- [x] 5.2 `docs/spec/plugins.md` 讓沒看過本專案的人能寫出外掛：含資料夾結構、stdin 與輸出約定、與 Claude Code 的差異表、同時安裝在 Claude Code 會執行兩次的提醒、權限風險與除錯方式；`docs/plan/roadmap.md` 的「明確不做」改為 plugin 市集、外掛自訂前端畫面與執行 Claude Code mod；`docs/plan/todo.md` 記錄本項；`.gitignore` 忽略根目錄的 `plugins/`。驗證：照文件步驟從空資料夾做出一個回傳固定 `systemMessage` 的外掛並在畫面看到結果；`git check-ignore plugins/x` 有輸出，且 `git check-ignore docs/examples/plugins/english-coach/coach.py` 沒有輸出。[after: 1.2, 4.2, 5.1]

## 6. 整體驗收

- [x] 6.1 在實際環境完成一次端到端確認：啟用 `english-coach` 後，在 Claude 會話與另一種 agent 的會話各送出一句英文，原文照常執行，面板出現建議，重新整理後對話紀錄裡沒有外掛內容。驗證：手動操作並記錄結果；`go test ./internal/... ./cmd/...` 與 `node --test scripts/*.test.cjs` 全部通過。[after: 3.1, 4.2, 5.2]

## 驗收紀錄

2026-12-27，合併前，Windows 本機：

- 6.1：在 Claude 會話與 Codex 會話各送出英文，原文照常執行，面板出現建議；重新整理後，對話與資料庫都沒有外掛內容。
- 4.1：以瀏覽器模擬 390px 寬（深色、淺色）與鍵盤開啟時的矮畫面，輸入框都看得到。

沒有驗收：手機實機、Telegram WebView，以及 Cursor、Antigravity、Kiro 會話。
