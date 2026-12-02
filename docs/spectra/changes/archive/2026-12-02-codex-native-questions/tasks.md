## 1. 技術門檻與提交邊界

文件結構與原生協議證據不等於產品完成。Linux已證無模型Default setter及新exec普通模式；Windows native NOT_RUN。Windows協議source parity在1.1列界限，依賴新Go transport的fake/EOF/程序樹/資料路徑在2.3實作後驗，不作不可能的實作前checkbox。既有編號/依賴及13個未勾狀態保留；本輪不taskdone。每項45–60分鐘仍是待實際diff/驗證耗時核實的估計。
- [x] 1.1 完成「先完成隔離與續接技術門檻」及 Native verification gates product enablement：PM核固定0.169.1 Linux隔離mock證據，Plan同RPC/question IDs→terminal→新程序無模型thread/settings/update Default→程序收束→新exec同thread。核setter模型呼叫0、最新有效Default developer模式、實際工具描述/handler限制，不以marker/exit0冒充；paid0/PID退出、Windows native NOT_RUN與協議持久化source parity界限明列。Windows Go fake/EOF/取消/路徑檢查待2.3實作後，不能以本證據免除。
- [x] 1.2 固定原54dirty與index基線及「以失敗反例驗證後精準提交」的範圍：列預計共享檔、本功能邊界、既有dirty依賴與fake CLI的PATH/SameFile防真provider計劃；用source manifest確認原dirty/index/HEAD不變，PM可據此核准單一垂直切片。fake防護實測在2.2/2.3；HEAD底稿feature patch獨立套用須產品diff存在後在4.4驗證，本前置任務不要求虛構patch、不stage或commit。

## 2. 模式與短命原生transport

- [x] 2.1 [after: 1.1, 1.2] 完成「僅Codex持久化可選模式」及 Explicit Codex mode preserves ordinary execution：先以測試證原資料缺省exec、非Codex/無權來源拒絕、忙碌與queue拒絕；再增codex_mode遷移、建立/owner WS切換與投影，切換在dispatch互斥域內且不改thread/history/model。以mode persistence、busy/queue race與guest投影測試驗證，遷移不得改舊資料語意。 expand階段只增欄/guard與不需provider退出的路徑；有thread的questions→exec在2.2/2.3完成setter前明確unsupported且不提交，不開未完成產品入口。
- [x] 2.2 [after: 2.1] 完成「每回合一次性stdio原生協定」及 Questions use one native process per turn的fake垂直切片：先寫固定schema fake RPC的失敗測試，再使questions路由initialize/start或resume/Plan/output/terminal並回收，普通exec argv不變。實作「離開Plan先保存Default且不呼叫模型」的短命無turn/start setter，等待同thread Default通知及程序退出；以fake斷言0模型回合、null使用builtin、不改prompt/history。以fake child的參數、model/effort/cwd/instruction、single-done、EOF/error及未fallback重送斷言驗證；不建立通用adapter框架。
- [x] 2.3 [after: 2.2] 將「離開Plan先保存Default且不呼叫模型」接到owner閒置模式切換，保Plan→無模型setter→新exec同thread/最新有效Default及原flags。先使setter拒絕/EOF/timeout/取消/DB失敗/owner競切反例RED，後補mode-change admission保留、收束後commit/broadcast與保舊模式；零隱藏prompt/模型turn。此時用實際Go runner的Windows fake child驗SameFile防真binary、stdio framing/EOF、argv/cwd/合成HOME、程序樹退出、RunNow不得早啟；記Windows native NOT_RUN。按相符hash重用本Linux協議證據，不為重驗而paid/native重跑；Go bridge新增缺口再作受控mock，不能換thread或常駐server。

## 3. 問答作用域、生命周期與介面

- [x] 3.1 [after: 2.3] 完成「重用問答生命週期並保原生作用域」及 Native identity and answer shape remain intact：先以同文字不同question ID、錯RPC型別、跨session/run-generation、重複答案反例RED，再新增獨立question callback與既有Claude小helper重用。驗證每個有效答案只回原RPC一次、依question ID保string array，錯誤零provider寫入，Claude原payload測試維持。
- [x] 3.2 [after: 3.1] 完成「owner守門與取消收尾維持原契約」及 Pending lifecycle retains admission and cancellation guarantees：先使owner競答、resolved/interrupt/EOF/timeout、晚答、browser重連、queue/RunNow競態測試RED，再補單次清理與互斥。驗證blocking才AWAITING_INPUT、active task不提早done、停止pause queue、RunNow待old PID退出才啟動、同backend重連不重送prompt；nonblocking明確unsupported。
- [x] 3.3 [after: 3.2] 完成 Owner-only question rendering protects secrets and Other semantics的既有QuestionCard垂直切片：UI實作前依ModernWeb查適用表單/可及性指引；用真卡片fixture先證secret/Other/null-options/無權限/斷線失敗，再作provider中性標題、互斥選項或文字、遮蔽secret與isOther控制。驗證鍵盤送出、錯誤解鎖、secret不進log/history/broadcast/storage/reconnect且斷線清值，不新增問答系統/依賴。
- [x] 3.4 [after: 3.3] 在既有composer控制入口提供Codex owner的「一般執行／Plan 問答」，保既有permission/model/effort與手機入口；先以非Codex/guest不可選、busy/queue拒絕與模式切換保thread的UI/WS反例RED，再接既有codex_mode_changed狀態。驗證setter pending/busy/失敗不假顯成功，回普通exec先確認Default且不重置session或題目ID，入口不宣稱Plan會任意實作，不啟Default開發中旗標。

## 4. 權限、回歸、獨立驗收與提交

- [x] 4.1 [after: 3.4] 完成 Unsupported execution sources fail explicitly：以guest含editor、MCP、roomWake、Room member job嘗試啟動或回答questions的真WS/fakeCLI反例RED，再在接納邊界明確拒絕。驗證零native啟動/答案寫入、無重複receipt/queue/Room報告；普通exec原授權不變。
- [x] 4.2 [after: 4.1] 跑本功能受影響codex/agent/ws/db/api測試、必要race、backend arch、frontend layer/CSS與真卡片/模式UI檢查，保存逐條命令/exit/範圍；逐項對spec scenarios建traceability。原54dirty的既有測試證據只在版本相符時重用；不跑真provider或將fake結果標成nativePASS。 Windows平台Go fake檢查須有2.3實作後實際結果，不能要求前置研究虛造；Linux protocol PASS不等於Windows native。
- [x] 4.3 [after: 4.2] 完成 Delivery excludes unrelated changes的獨立spectra-verify與spectra-review：核隔離native-gate、ID/secret/owner/取消/回普通exec、所需文件與局部checks，清楚列遺留風險。存在Critical、安全反例失敗或native門檻未過即不准交付；PM核證後才進提交，不以CLI DONE代替feature完成。
- [x] 4.4 [after: 4.3] 依「以失敗反例驗證後精準提交」與已授權的本功能local commit，使用精準feature patch／必要temporary index檢查HEAD基底的cached diff；確認spec/design/tasks及必要產品/tests獨立成立、原54dirty未混入或被還原、無額外stage。紀錄commit hash與範圍，保留其他dirty，不push/CI/tag/release；若依賴舊dirty無法拆開，列具體依賴交PM，禁止混提交。
