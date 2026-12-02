## Why

使用者需要 Codex 的原生選項問答，並已同意以 Claude 現有問答介面與生命週期為參考。官方 0.169.1 的 exec 明確拒絕 request_user_input；app-server 有 Plan 阻塞問答協定，因此需增加明確可選的 Codex 問答模式，保留普通 exec 工作。

## What Changes

- 新增僅 Codex owner 可選的持久化 codex_mode：exec 為既有預設，questions 表示下一回合使用 native Plan 問答；閒置且無待處理工作時才可切換。
- 在技術前置門檻通過後，questions 以每回合一次性 app-server stdio 連線處理原生請求與回覆，不用 PTY、不建立共享常駐 daemon、不啟用 Default 模式開發中旗標。
- 復用 Claude 的 question_request/card/answer/reconnect/cancel 與 owner-only 規則，新增獨立 question callback，保留 Codex RPC、thread、turn、item、question IDs、secret 與 Other 語意。
- 保持既有 session、指令、model/effort、permission、歷史、附件、queue/RunNow 與非 Codex 行為；對不支援的自動工作室與分享操作明確拒絕，不冒充一般 tool approval。
- 先完成無網路 Linux 容器的 native mock-provider 問答及獨立 Windows fake/process/source-parity 檢查、跨程序續接及返回 exec 證據，再以 fake CLI/WS/UI 的失敗反例驅動最小產品實作；verify/review 通過後僅提交此功能，不 push。

## Capabilities

### New Capabilities

- `codex-native-questions`: 可選 Plan 原生問答、可靠的請求作用域、owner 答覆、秘密答案保護及取消／續接與普通 exec 相容契約。

### Modified Capabilities

無。既有 session-custom-instructions、composer-model-controls 與 claude-ask-auto-allow 的已公布要求維持，新增模式的可見行為由新 capability 描述。

## Impact

- 預計接點：internal/codex/runner.go 與必要的 Codex stdio RPC 檔、internal/agent/runner.go、internal/ws/question.go、internal/ws/conn_agent.go、internal/ws/conn_loop.go、internal/ws/conn_setup.go、internal/ws/taskmanager.go、internal/ws/dispatch.go。
- 模式持久化與投影：internal/db/session.go、internal/db/migrate.go 的現有遷移入口、internal/api/session.go 與 server/guest 的 owner/guest 投影；前端限既有 composer controls、internal/static/js/chat/SessionActionCards.js 與 internal/static/js/hooks/useChatSocket.js 的必要接點。
- 文件：docs/spec/codex-cli.md 與本變更的 proposal、spec、design、tasks。無新增依賴或通用 transport 框架。
- Linux固定0.169.1原生協議已證Plan問答、無模型thread/settings/update保存Default、再新程序exec同thread及有效普通模式。離開questions採短命控制程序確認/收束後才提交MiniApp模式；不加模型清理回合，未選Plan的普通session仍只exec。Windows native未跑，source parity與實作後Windows fake/取消/stdio檢查分開；全部產品安全與review gate維持。
- 原 54 個 dirty 檔與 index 必須保留；後續 commit 不得混入既有 bcrypt、AGY、indicator、quota 或 SignPath 文件變更。
