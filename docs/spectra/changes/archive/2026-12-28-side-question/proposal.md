## Why

長任務進行中想問一個小問題時，現在只能插話或排隊，兩種都會寫進主對話，佔用脈絡並干擾正在做的事。Claude Code 的 `/btw` 解決的就是這件事，但它是互動模式的指令，MiniApp 走 `-p`，要自己做。Codex 的 app-server 也有對應的分叉功能。

## What Changes

- 在 Claude 或 Codex 會話輸入 `/btw <問題>`，會用目前的對話內容回答，答案顯示在浮層。
- 側問與答案都不寫進主對話、訊息紀錄與佇列，主任務執行中也能用。
- 側問不能執行任何工具，只能根據已有的對話內容回答。
- 其他 agent 不顯示這個指令；手動輸入時提示不支援，不會當成一般訊息送出。

## Capabilities

### New Capabilities

- `side-question`: 不影響主對話的一次性側問，含適用條件、工具限制、取消與顯示。

### Modified Capabilities

（無）

## Impact

- Affected specs: side-question
- Affected code:
  - New: internal/agent/side.go, internal/codex/app_server_side.go, internal/ws/conn_side.go, internal/static/js/chat/SideQuestionDialog.js, internal/static/js/hooks/sideQuestion.js, scripts/side-question.test.cjs
  - Modified: internal/agent/runner.go, internal/claude/runner.go, internal/codex/runner.go, internal/codex/app_server_chat.go, internal/codex/app_server_schema.go, internal/ws/conn.go, internal/ws/conn_setup.go, internal/ws/conn_dispatch.go, internal/ws/handler.go, internal/static/js/chat/ChatView.js, internal/static/js/hooks/useChatSocket.js, internal/static/js/ui/uiAtoms.js, internal/static/index.html, docs/features.md, docs/features.zh-TW.md, CHANGELOG.md
- 每次側問會用到該會話帳號的額度。
