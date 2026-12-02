## Context

使用者已同意新增可選問答模式並參考 Claude runner；不再重問route。本變更的普通 Codex 工作仍走 exec。官方0.169.1／rust-v0.169.1固定commit c376cf7396eff83ce4c6ac61b9553df142e7a0be的exec handler主動拒絕request_user_input，app-server則提供item/tool/requestUserInput。Plan為blocking；Default開發中旗標的nonblocking模式不納入。

現有RunOptions只有RequestPermission；Claude問答透過newQuestion/questionResolve、question_request/answer/resolved、QuestionCard及ctx取消維持。現有questionResolve以題目文字作key，QuestionCard固定Claude標題、總顯示Other，不能直接保真Codex IDs/secret。這些既有來源已在研究時打開核對。

文件準備與native技術門檻分開：本機Windows CLI在app-server啟動時使用預設LoaderOverrides並載入系統層；其ProgramData Known Folder／HKLM requirements路徑不受子程序HOME/CODEX_HOME重定向。Windows dirs6的home_dir亦經Known Folder決定個人skills根候選。因此沒有探實機registry/config/skills，沒有啟Windows native。先前Linux直接exec仍保留Plan；本次已證官方無模型setter持久化Default後，新exec可繼承普通模式。不把Linux協議成功當Windows native或產品完成。

## Goals / Non-Goals

**Goals:**

- 提供僅owner明確選用的Codex Plan問答，原session/模型/指令及普通exec預設保持。
- 使用官方stdio協定同RPC ID回覆，沿既有問答介面實現owner權限、一次消費、取消及重連，不另造平行問答服務。
- 完成可移交的測試、驗證與精準local commit步驟；native環境不安全或續接證據不成立時停止啟用。

**Non-Goals:**

- 不遷移所有Codex工作、不新增PTY、共享daemon、通用多provider transport framework、SDK依賴或MCP問答替代工具。
- 不改其他provider、quota、既有bcrypt/AGY/indicator/SignPath工作，不push/CI/tag/release。
- 不在本job改產品，不為了PoC讀真個人設定、registry、auth、sessions、MCP或skills，不建立新帳號/VM或patch binary。
- 不將Plan宣稱為任意實作模式，不支援Default nonblocking問答，不以prompt猜答案。

## Decisions

### 先完成隔離與續接技術門檻

**Supersedes**: codex-native-questions / 先完成隔離與續接技術門檻（原 Windows-only 環境先決條件）

以已授權的單一 task-owned Linux 容器取得平台共通原生協議證據；不再要求先提供 Windows 原生乾淨環境。官方 Python image 鎖 digest，固定官方 Linux 0.169.1 asset 並記錄 hash/來源，無個人或 host repo/socket 掛載，runtime network none。僅 task input唯讀/output可寫與合成 HOME/CODEX_HOME/cwd；loopback mock及dummy key在容器內。每個 Docker 命令使用指定空 config與明示 engine pipe。不安裝套件、不碰正式服務、不移除容器，僅停止自有程序。

Linux 原生 PASS 必須與 Windows native NOT_RUN 分開。Windows source parity於協議研究先查；產品Go transport實作後（task2.3），另以 fake child/程序樹取消、stdio framing/EOF、可執行路徑/argv/cwd、跨程序資料路徑及官方固定版本 source parity 驗證；不是 Windows native compatibility 宣稱。存在平台特有 protocol/persistence 不相容或任一未解安全問題時阻擋啟用，PM獨立核證合併證據。保留 IDs、blocking、privacy、跨程序 resume及返回exec全部硬門檻；不以 Linux替代取消/Windows程序檢查。

原生序列使用全新合成cwd、CODEX_HOME、子程序HOME（Windows檢查另列USERPROFILE）、容器隔離的檔案auth store、loopback SSE mock provider和dummy key。檢查config來源後才initialize→new thread→Plan question→same RPC/question IDs answer→terminal；新程序resume相同合成thread與marker，再切回普通exec續接同thread。除request_user_input外的工具一律拒絕。每步60秒是已批准的安全上限，不是性能估計；失敗最多一次具體修正重試。所有自有PID/port收束。

通過標準為實際官方binary連mock provider的事件、request body與provider thread ID證據，不能只靠fake通過。隔離、問答、跨程序resume、Plan返回exec任何一項未過，gate維持blocked，禁止啟用產品或宣稱完整feature可提交。

### 離開Plan先保存Default且不呼叫模型

**Supersedes**: codex-native-questions / 每回合一次性stdio原生協定（questions返回exec直接續接、不顯式保存模式的舊假設）

固定官方0.169.1的thread/settings/update.collaborationMode是experimental無模型setter。handler送Op::ThreadSettings，core將thread所屬快照持久化；新程序resume優先還原該快照。collaborationMode.settings.developer_instructions=null選官方builtin Default，不注入假切換prompt。Linux一次原生序列證明：Plan出題及答覆兩次mock請求；新程序resume→settings/update(Default)→thread/settings/updated確認→程序退出，模型請求維持兩次；下一個真正使用者prompt直接exec同thread，只有一次模型請求，最新有效developer collaboration指令為Default，明示歷史Plan不再active。共三次mock HTTP，paid0，不以exit0/marker或歷史Plan字串存在判模式。

request_user_input依然出現在工具清單，但描述限定Plan；固定handler按current mode拒絕Default，不能將工具名稱存在解讀成Default問答支援，也不啟用開發中旗標。此PoC未要求Default出題，工具拒絕屬source依據，產品fake反例另驗。

owner由questions選回exec且provider thread非空時，先在dispatch同一互斥域取得mode-change admission保留，無active/pending/queue/RunNow收尾；所有競爭啟動與另一切換回busy。保留期間不把UI/DB模式先改exec。以單一短命stdio控制程序initialize→resume原thread→thread/settings/update（Default、原model/effort、builtin instructions）→匹配thread/settings/updated Default→關stdin並等待程序完成；成功收束後才在互斥域核generation、保存codex_mode=exec並broadcast。這是使用者可見的模式切換等待，不是隱藏模型回合、prompt、receipt或Room完成事件；不觸動下一個user prompt。

timeout/EOF/unsupported/取消或持久化失敗時保舊MiniApp模式、不廣播成功、不fallback或暗送prompt，釋放保留且收束自有程序。provider可能已保存Default但MiniApp仍questions時，下次questions本來就顯式Plan；使用者重試同mode setter可冪等收斂，不改rollout或換thread。此跨DB/子程序失敗窗口、並發拒絕及重啟行為必須在產品TDD驗證。本輪只證協議，不假稱Go已實作。

全新無thread的questions→exec可直接持久化；舊session預設exec、exec→exec及所有從未選Plan的會話保持原exec，無額外app-server。此策略不需要下一個實際prompt改走Default app-server，故不採該備案，也不全面遷移runner。模式切換增加程序啟停與持久化等待，無額外模型生成費；mock耗時不是實際帳戶延遲估計。版本不支持setter則顯式錯誤並保模式，不能無聲回退。

### 僅Codex持久化可選模式

新增Session欄位codex_mode，值為exec或questions；新遷移將既有資料預設exec，不重寫歷史或provider thread。這是Codex專屬字段，不借permission_mode或input_mode混用Plan。owner在既有composer controls旁選「一般執行／Plan 問答」；問答標籤明示先規劃，不自動實作。

建立session可接受codex_mode，非Codex值拒絕；後續切換沿WS set_codex_mode，伺服器在session dispatch同一互斥域內確認無active task、question/permission/shell pending、queue或RunNow收尾。questions→exec有thread時先依「離開Plan先保存Default且不呼叫模型」完成provider模式確認與程序收束才寫入；其他情況可直接寫入。違反回busy/forbidden/invalid並保原值。guest投影不提供可變模式；非Codex不顯示選擇器。工作室成員或share/MCP/roomWake的questions執行明確拒絕，不靜默變exec；不得因拒絕已接納工作而重複enqueue或完成Room job。

採session模式且queue非空不能切換，避免另存每queue項的transport旗標。回普通exec同樣需閒置，且必須保留原provider thread；跨route續接由技術門檻先證明。

### 每回合一次性stdio原生協定

questions每回合使用一個短命app-server子程序；離開Plan另有一次無模型短命控制程序，無port/PTY/共享daemon。initialize/initialized、明確thread/start或thread/resume與turn/start的shape以固定schema為準；完成/取消後回收。普通exec buildArgs及flags不改。model、effort、cwd、creation-only developer instructions與現有permission/sandbox政策須語意等值；Plan限制只能更窄，不能暗中放寬安全政策。

native reader依當前thread/turn接收正常assistant/terminal事件並轉為既有agent.Event；只在terminal及程序收尾狀態一致時完成一次，禁止從question顯示推done。新增的question callback與RequestPermission分開；不得由tool approval事件造普通選項，反之亦然。不支援的RPC/協定或版本明確失敗，不退回exec重送同prompt。

### 重用問答生命週期並保原生作用域

RunOptions新增問答callback，request含questions、blocking及供runner持有的native correlation；回覆保question ID→string array。runner持有原型別RPC id、threadId、turnId、itemId；server產生獨立web RequestID並綁session/run generation，前端不得指定provider routing。

ws/question.go保留Claude建構/回覆格式，新增Codex建構與映射分支，抽出conn_agent.go既有pending登記/清理/broadcast/ctx等待的小helper，不整段重構dispatcher。Native問題以ID而非文字去重；同文字不同ID可並存。只接受blocking請求；nonblocking被明確拒絕，不虛假凍結模型。設計防護上限為3題、每題4個選項、單欄/答案16000 UTF-8 bytes；這些是本功能的輸入政策常數，若官方schema超出，明確unsupported而非截斷或卡住。每題回一個互斥選項或一個文字答案，不因array型別猜多選。

options=null時是文字題；有options時isOther控制自由文字，false不能提交自由文字。isSecret使用遮蔽輸入，答案只存在待送/回覆的記憶體，不寫log/history/activity/DB/瀏覽器storage，不納入重連payload；斷線清除secret輸入。送給provider後的上游保留不在MiniApp保證範圍。

### owner守門與取消收尾維持原契約

沿conn_loop的owner-only答案規則，guest含editor、MCP、roomWake均拒絕。兩個owner競答只能成功一次，過期/重複/錯session或generation回question_error且零provider寫入。secret答案不廣播其他連線。

前端斷線但backend turn仍活著時，owner重連收到同web RequestID與問題定義，不重啟thread或重送prompt；backend程序死亡後不恢復虛構RPC。serverRequest/resolved、turn完成/失敗、EOF、timeout、interrupt皆清除相符pending一次。取消採turn/interrupt與ctx程序樹收尾，不把拒絕字串或預選值當使用者答案。

questions等待時task仍active。停止暫停queue；RunNow先走既有interrupt及等待收尾，下一項不能和舊resume並行。既有Room報告、receipt與read語意不改，拒絕不支援來源應在可行的接納邊界前完成。

### 以失敗反例驗證後精準提交

先寫固定schema的fake CLI/WS/UI反例，再最小接入；測試PATH與SameFile確認fake不是真binary。必要原生mock-provider驗證僅在隔離門檻通過的環境做；fake結果不可替代native gate。UI實作階段讀ModernWeb相應指引，沿QuestionCard的語意表單與鍵盤操作，不加依賴。

變更橫跨同一session後端/前端檔案，相關tasks順序執行。受影響Go、race、arch、前端layer/CSS及問答UI檢查後，由獨立review核native mapping/權限/回退。最終只對本功能before→after patch作stage；原54dirty與index邊界有hash。不能git add全部、stash/reset/新worktree或混提交；對HEAD不能獨立成立的dirty依賴交PM處理，commit後不push。

## Implementation Contract

**In scope:** owner可選Codex問答模式與持久化/投影、短命native stdio transport、既有question callback/card最小擴充、隔離native gate、fake安全反例及局部驗收與精準commit。

**Out of scope:** 全面runner遷移、Default開發中旗標、PTY/daemon/MCP替代、既有未提交功能、真帳戶資料、正式服務、發布或帳戶操作。

**Observable behavior:** 舊Codex session開啟仍是exec；owner在閒置無queue時可選questions。模型原生出題則顯示對應選項/文字題，使用者答案回同native request；停止或完成後卡片消失且late回答失效。模式選擇不重置provider thread或model/instruction；無權限來源無法啟動/回答。

**Interface:** Session JSON新增codex_mode；owner WS set_codex_mode與codex_mode_changed傳exec/questions；question_request保web request_id及原生question_id/isOther/isSecret的可顯示字段；question_answer只含web ID與答案，不接受native routing。保既有Claude payload相容。guest不提供模式寫入口或secret答案。

**Failure:** 模式setter失敗保MiniApp舊模式且不重送user prompt；provider已改但DB未改的窗口依模式重試/下一questions顯式Plan收斂。invalid/busy/forbidden/unsupported/protocol EOF以現有error/question_error/失敗紀錄明示；保原session ID與部分輸出，清理pending並回收自有child。不得fallback重送、假done、吞型別或把取消變同意。schema不符或隔離gate未過不得發布問答可用宣稱。

**Acceptance:** 任務中的native-gate.json、mode persistence/guard測試、native-ID/secret/Other fake反例、owner/guest/MCP/跨session once測試、reconnect/queue/RunNow生命周期、Plan→無模型Default setter→exec同thread的最新有效模式/工具語意及marker、模式提交前取消/EOF/DB失敗、Windows Go fake child實測及既有普通exec/Claude回歸均有實際結果；verify/review與精準cached diff通過才允許功能commit。

## Risks / Trade-offs

- [Linux 原生協議與 Windows 平台證據須分開] → 依 native-gate.json 如實記錄各項結果、paid0；前置task要求隔離容器與Windows協議source parity；Windows新Go程序/stdio/取消等檢查在transport實作後task2.3，交付前必過，不探個人資料、不把文件ready當implementation ready。
- [app-server實驗協定或CLI升級] → 固定版本/schema fixtures與unsupported錯誤；新版本需證據更新，不猜兼容。
- [setter為experimental且模式提交有跨程序/DB窗口] → 固定版本、匹配Default通知且收束後才提交，失敗保舊模式；Linux成功不免除Go fake、Windows生命周期與review，不新thread或常駐server。
- [secret保留／廣播洩漏] → server與前端僅記憶體、禁止raw frame log、斷線清secret及全路徑反例；不承諾provider內部不保留。
- [新增mode遷移與舊dirty共享] → expand新欄預設exec、既有投影回歸；審查精準patch，原有dirty不回滾或混提交。
- [功能可能超過單task預估] → tasks每項工量是未實測的45–60分鐘估計，以第一次實作diff與檢查時間反證；超出則按可驗收行為拆分，不省安全測試或無限擴包。
