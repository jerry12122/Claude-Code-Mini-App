## 1. 先確認

- [x] 1.1 在隔離環境用真實 Claude 確認 auto 模式下帶 `--allowedTools` 重跑能否放行被擋下的動作，依設計「「允許」按鈕由實測決定」判定。對應需求「Blocked actions are visible and every offered button works」。驗證：結果與次數寫回 design.md 的 Context。

## 2. 後端

- [x] 2.1 claude 會話可儲存並使用 `auto`，cursor、codex 等退回 `default`；MCP 工具的模式說明列出 `auto`。對應需求「Claude sessions can select auto mode」；設計「只有 claude 加 auto」。驗證：`internal/agent` 表格測試照規格的 Example。
- [x] 2.2 任務權限上限依設計「權限等級」排序。對應需求「Task permission is capped by the manager」。驗證：`internal/ws` 表格測試照規格的 Example，加上總管 `default` 要求 `auto` 得到 `default`。[after: 2.1]

## 3. 介面

- [x] 3.1 Claude 的權限選單有「自動審查」與設計「介面文字」的警語，聊天頂列顯示對應標籤。對應需求「The interface states the limits of auto mode」。驗證：前端測試；320px 與桌面寬度無溢出。[after: 2.1]
- [x] 3.2 auto 模式的授權對話框依 1.1 的結果呈現。對應需求「Blocked actions are visible and every offered button works」。驗證：前端測試涵蓋 auto 與非 auto 兩種模式的按鈕。[after: 1.1, 3.1]

## 4. 收尾

- [x] 4.1 隔離環境用真實 Claude 跑一次：正常動作不跳授權、工作目錄外的受限動作被擋且看得到；CHANGELOG 加上說明。驗證：回報實測結果。[after: 2.2, 3.2]

## 5. 擋下後強制執行

- [x] 5.1 授權卡提供「跳過授權重跑」，確認後只有這一回合用 `bypassPermissions`，訪客與代管代理不可用。對應需求「The owner can rerun a blocked turn without review」；設計「跳過授權重跑」。驗證：後端與前端測試，加一次真實 Claude 實測。
