## Why

使用者想在送出英文 prompt 後，看到文法與用字建議。這類需求之後還會有，但每個人要的都不同，而且多半要另外花模型額度，不適合內建進開源專案。

大家手上已經有 Claude Code，因此外掛格式直接採用 Claude Code 的 plugin 與 command hook 協議，不另外發明一套。同一個外掛資料夾可以同時給 Claude Code 與 MINIAPP 使用。

## What Changes

- 新增外掛資料夾 `plugins/`（在伺服器工作目錄，與 config.yaml 同一層）。每個子資料夾是一個 Claude Code plugin。
- 支援 `UserPromptSubmit` 事件的 command hook：擁有者的訊息被接受後，在背景執行外掛。stdin 收到與 Claude Code 相同欄位的 JSON，stdout 的 `systemMessage` 顯示在輸入框上方的面板。
- 外掛由 MINIAPP 執行，不經過 agent CLI，因此 Claude、Codex、Cursor、Antigravity、Kiro 會話都能用。
- 原文照常送出，不等外掛；外掛的結果不進對話、不進資料庫。
- 設定頁新增「外掛」：列出外掛、逐一開關（預設關閉）、列出每個外掛用到但 MINIAPP 不支援的部分。
- 附一個範例外掛 `english-coach`：指出文法問題與更適合的單字，附中文原因。
- 修改 `docs/plan/roadmap.md`：「明確不做」的「plugin 系統」改成「plugin 市集、外掛自訂前端畫面、在 MINIAPP 內執行 Claude Code mod」。

## Capabilities

### New Capabilities

- `claude-hook-plugins`: 探索、開關與執行 Claude Code 格式的 command hook 外掛，並把結果顯示在聊天畫面。

### Modified Capabilities

（無）

## Impact

- Affected specs: 新增 `claude-hook-plugins`
- Affected code:
  - New:
    - internal/plugins/plugins.go
    - internal/plugins/run.go
    - internal/plugins/plugins_test.go
    - internal/plugins/run_test.go
    - internal/db/plugin_settings.go
    - internal/db/plugin_settings_test.go
    - internal/api/plugins.go
    - internal/server/plugin_settings_test.go
    - internal/ws/conn_plugins.go
    - internal/ws/conn_plugins_test.go
    - internal/static/js/hooks/pluginMessages.js
    - internal/static/js/chat/PluginPanel.js
    - internal/static/js/ui/PluginSettings.js
    - scripts/plugin-messages.test.cjs
    - docs/spec/plugins.md
    - docs/examples/plugins/english-coach/.claude-plugin/plugin.json
    - docs/examples/plugins/english-coach/hooks/hooks.json
    - docs/examples/plugins/english-coach/coach.py
    - docs/examples/plugins/english-coach/instruction.txt
    - docs/examples/plugins/english-coach/test_coach.py
    - docs/examples/plugins/english-coach/README.md
  - Modified:
    - internal/arch/arch_test.go
    - internal/ws/dispatch.go
    - internal/ws/conn_steer.go
    - internal/ws/conn_setup.go
    - internal/ws/conn.go
    - internal/ws/handler.go
    - internal/server/routes.go
    - internal/static/index.html
    - internal/static/js/chat/ChatView.js
    - internal/static/js/hooks/useChatSocket.js
    - internal/static/js/ui/SettingsModal.js
    - internal/static/js/vendor/tailwind.css
    - docs/spec/backend-architecture.md
    - docs/plan/roadmap.md
    - docs/plan/todo.md
    - .gitignore
  - Removed: （無）
- 相依套件：不新增 go.mod 條目
- 安全：啟用外掛等於允許它以伺服器帳號的權限執行程式，並讀到擁有者送出的訊息
