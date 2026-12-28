## Why

Claude 會話現在只有「每次問」與「跳過授權」兩種實用選擇。Claude Code 的 auto mode 由分類模型審查動作，介於兩者之間，手機上可以少按授權又不必完全放行。

## What Changes

- Claude 會話的權限模式新增 `auto`，傳給 CLI 的 `--permission-mode auto`。
- 介面標明 auto 不是沙盒：工作目錄內的檔案改動不經審查。
- 任務空間的權限上限把 `auto` 排在「自動編輯」之上、「跳過授權」之下。
- 授權對話框在 auto 模式下的「允許」行為，依第一個任務的實測結果決定保留或移除。

## Capabilities

### New Capabilities

- `claude-auto-mode`: Claude 會話的 auto 權限模式，含被擋下動作的呈現與任務權限上限。

### Modified Capabilities

（無）

## Impact

- Affected specs: claude-auto-mode
- Affected code:
  - New: 無
  - Modified: internal/agent/permission.go, internal/ws/task_create.go, internal/ws/conn_turn.go, internal/mcp/tools.go, internal/static/js/ui/uiAtoms.js, internal/static/js/core/core.js, internal/static/js/chat/SessionActionCards.js, CHANGELOG.md
- 需要支援 auto mode 的 Claude Code 版本與模型。
