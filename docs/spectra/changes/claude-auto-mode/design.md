## Context

`agent.PermissionModes` 決定各 agent 可用的模式，其他值會被 `NormalizePermissionMode` 退回 `default`。`internal/claude/runner.go` 把模式原樣傳給 `--permission-mode`。被拒絕的動作由 `result.permission_denials` 進到授權對話框（`retry_tools`），按允許會以 `--allowedTools <整個工具>` 重跑該回合。

2026-12-28 以 Claude Code 2.1.355、Haiku 5.5 在隔離環境實測（各一至兩次）：

- `-p` stream-json 下 auto 可用；被分類器擋下時送出 `permission_denied` 事件，`result.permission_denials` 有該指令，miniapp 照常跳出對話框。
- 工作目錄內的寫入不經審查，自訂 `hard_deny` 規則也沒擋。
- 只放在工作目錄 `.claude/settings.local.json` 的 `autoMode` 規則沒有生效；`--settings` 帶入的有效。
- 按允許後確實以 `--permission-mode auto --allowedTools Bash` 重跑，但模型自行放棄，能否放行**尚未確認**。

任務 1.1 的結果（同日、同版本，直接呼叫 CLI，`hard_deny` 規則，只計模型實際呼叫工具的次數）：

- `--allowedTools Bash`：嘗試 3 次，3 次被分類器擋下。
- `--allowedTools "Bash(<完整指令>)"`：嘗試 4 次，4 次直接執行。
- 原因與官方文件一致：進入 auto 模式時會丟棄任意執行類的寬鬆放行規則，窄規則保留。

判定：miniapp 現行的「允許」（整個工具）**不能放行**，auto 模式不提供該按鈕。改送單一指令的窄規則可行，但會繞過 `hard_deny`，不在本次範圍。

## Goals / Non-Goals

**Goals**

- Claude 會話可以選 auto，被擋下時使用者看得到是哪個動作。
- 任何授權按鈕都要真的有作用。

**Non-Goals**

- 在 miniapp 編輯 auto mode 的分類規則。
- Claude 以外的 agent。
- 把 auto 設為新會話預設值。
- 顯示分類器的額外用量。

## Decisions

### 只有 claude 加 auto

`PermissionModes` 的 claude 分支加入 `auto`；Cursor 目前和 claude 共用預設分支，要分開，不得拿到 `auto`。

### 權限等級

`default`(0) < `acceptEdits`、`plan`(1) < `auto`(2) < `bypassPermissions`、`yolo`(3)。任務權限不得高於總管。

### 「允許」按鈕由實測決定

先做任務 1.1。判定方式：用一個分類器穩定擋下、且使用者明講也不解除的動作，比較帶與不帶 `--allowedTools` 的重跑結果，各至少三次，以模型實際嘗試過的次數為準。

- 能放行：保留按鈕，說明文字加上「本次重試中該工具不再經過審查」。
- 不能放行或無法穩定判定：auto 模式的對話框只列出被擋的動作與「關閉」，並提示改用別的模式。

### 跳過授權重跑

使用者 2026-12-28 要求擋下後能強制執行，選擇整回合重跑。只放行單一指令的做法實測擋不住管線指令（`a | b`），hook 放行同樣無效。重跑的回合以 `bypassPermissions` 執行，範圍不限於被擋的那個動作，因此要二次確認、只給擁有者、不寫回會話。只接受擁有者的介面連線（拒絕訪客、agent、工作室喚醒連線），且該回合不收插話。

2026-12-28 實測（Haiku 5.5、規則文字 Claude 看得到的情境）：被分類器擋下後跳過授權重跑，3 次有 2 次 Claude 照做、1 次自行放棄。**不保證執行**。另外，CLI 對組合指令的逐段檢查在 miniapp 裡走回合中的即時詢問，那種「允許」本來就有效，auto 模式照常提供。

### 介面文字

選項標籤「自動審查」。選中時顯示：「由模型審查後自動執行。不是沙盒：工作目錄內的檔案改動不會審查。」

## Implementation Contract

- `permission_mode` 可存 `auto`（僅 claude）；其他 agent 收到 `auto` 退回 `default`。
- 既有模式的 CLI 參數不變。
- CLI 或模型不支援 auto 時，回合以 CLI 的錯誤訊息失敗，沿用既有失敗呈現，不自動降級成其他模式。
- 驗收：單元測試加上一次真實 Claude 的隔離環境實測。

## Risks / Trade-offs

- 分類器的判斷不保證正確；介面不得用「安全」描述這個模式。
- 實測樣本少，CLI 版本更新可能改變行為。
- 重跑放行整個工具，比畫面上顯示的單一指令寬。
