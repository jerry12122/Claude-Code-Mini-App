## Why

agent 等授權時，Telegram 只會說「需要授權確認，請開啟 App」，人在外面要多開一次 Mini App 才能按允許。直接在通知上看到指令並決定，是遠端操控最常用的一步。

## What Changes

- 設定新增「在 Telegram 通知直接允許或拒絕」，預設關閉。
- 開啟後，回合中途的授權通知會附上完整的工具內容與「允許一次」「拒絕」按鈕。
- 內容放不進一則訊息時不給「允許」，只能拒絕或到 App 看完整內容。
- 開著 App 鎖定時同樣不給「允許」，避免拿到手機的人繞過鎖定。
- 在任何一處回答後，Telegram 訊息會改成處理結果並移除按鈕。
- 伺服器以 long polling 接收按鈕回覆，不需要公開網址。

## Capabilities

### New Capabilities

- `telegram-permission-buttons`: 從 Telegram 通知回答授權請求，含身分驗證、單次有效、內容顯示與接收通道。

### Modified Capabilities

（無）

## Impact

- Affected specs: telegram-permission-buttons
- Affected code:
  - New: internal/tg/callback.go, internal/ws/perm_telegram.go, internal/server/telegram_callback.go, 對應的 Go 測試, scripts/telegram-permission-buttons.test.cjs
  - Modified: internal/ws/taskmanager.go, internal/ws/conn_agent_perm.go, internal/ws/quota_guard.go, internal/agent/runner.go, internal/kiroacp/client.go, internal/kiroacp/runner.go, internal/antigravity/acp_runner.go, internal/api/settings.go, internal/db/general_settings.go, internal/server/server.go, internal/server/routes.go, internal/static/js/core/core.js, internal/static/js/ui/GeneralSettings.js, docs/features.md, docs/features.zh-TW.md, docs/privacy.md, docs/plan/roadmap.md, CHANGELOG.md
- 開啟後，待授權的指令或檔案內容會經過 Telegram 的伺服器。
- 同一個 bot 若已設 webhook 或由另一個程式接收更新，這個功能無法使用。
