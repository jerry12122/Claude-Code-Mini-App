## Why

在手機上對 agent 下指令要打很多字。iPhone 鍵盤雖然能聽寫，但沒有地方告訴它 commit、README、Codex 這類詞。

2026-12-28 用 iPhone 錄了 10 句中英混講的指令實測：沒給專有名詞時，`gemini-transcribe-1` 只對 2 句；給了之後對 6 句；經 OpenRouter 使用 `qwen/qwen-audio-3.1-asr-flash` 並附上情境句對 8 句，辨識約 0.6 到 2.9 秒。同一批錄音改用 Antigravity 訂閱直接附音檔，每句各開一個程序、附上專有名詞，三輪共 30 句意思全對，模型回應約 2 到 5.4 秒，而且不用 API key。

不是每個人都有 Antigravity，各家的準確度、價格與隱私條件也差很多，所以要讓使用者自己選服務並調整參數。

## What Changes

- 聊天輸入框新增麥克風按鈕：點一下開始錄音，再點一下結束，文字插進游標處，由使用者確認後自己送出。
- 設定 → 外掛最上面新增「內建外掛」，裡面有「語音輸入」：一個開關（預設關閉）和「設定」按鈕。程式在 MINIAPP 裡，不能單獨安裝或移除。
- 語音輸入的設定頁依建議順序可選「Antigravity 訂閱（建議）」「Gemini API（可免費）」「OpenRouter（付費）」。順序只是建議，不會自動換服務。選了哪一個就只顯示它的欄位：
  - Antigravity 訂閱：模型。使用伺服器上已登入的 `agy`，不用 API key。
  - Gemini API：API key、模型、語言。
  - OpenRouter：API key、模型（從線上清單選）、語言、情境句。
  - 共用：專有名詞清單、是否轉成台灣正體。
- 語音輸入的設定頁可以錄一小段測試，直接看到辨識結果與等待時間。
- 伺服器新增語音辨識 API，由伺服器呼叫所選服務並持有 API key。MINIAPP 不保存錄音與文字；Antigravity CLI 自己留下的對話紀錄用完就刪。
- 辨識結果預設轉成台灣正體，因為 Qwen 多半輸出簡體。
- 隱私文件、功能文件、設定說明與第三方授權清單同步更新。

## Capabilities

### New Capabilities

- `voice-input`: 聊天輸入框的語音輸入，以及辨識服務的選擇與參數設定。

### Modified Capabilities

(none)

## Impact

- Affected specs: `voice-input`（新增）
- Affected code:
  - New:
    - internal/stt/stt.go
    - internal/stt/models.go
    - internal/stt/taiwan.go
    - internal/stt/opencc/
    - internal/stt/stt_test.go
    - internal/stt/models_test.go
    - internal/stt/taiwan_test.go
    - internal/antigravity/dictation.go
    - internal/antigravity/dictator.go
    - internal/antigravity/dictation_test.go
    - internal/db/voice_settings.go
    - internal/db/voice_settings_test.go
    - internal/api/voice.go
    - internal/api/voice_settings.go
    - internal/server/voice_test.go
    - internal/static/js/hooks/voiceSettings.js
    - internal/static/js/hooks/useVoiceInput.js
    - internal/static/js/ui/VoiceControls.js
    - internal/static/js/ui/VoiceSettings.js
    - scripts/voice-input.test.cjs
  - Modified:
    - internal/arch/arch_test.go
    - internal/server/routes.go
    - internal/server/limits.go
    - internal/static/index.html
    - internal/static/js/chat/ChatView.js
    - internal/static/js/hooks/composerDrafts.js
    - internal/static/js/ui/icons.js
    - internal/antigravity/acp.go
    - internal/antigravity/acp_session.go
    - internal/antigravity/runner.go
    - internal/antigravity/runner_test.go
    - internal/server/server.go
    - scripts/image-receipt-ui.test.cjs
    - internal/static/js/ui/PluginSettings.js
    - internal/static/js/vendor/tailwind.css
    - docs/spec/backend-architecture.md
    - docs/spec/plugins.md
    - docs/spec/plugins.en.md
    - docs/privacy.md
    - docs/features.md
    - docs/features.zh-TW.md
    - docs/third-party-dependencies.md
    - CHANGELOG.md
  - Removed: (none)
- 相依：不新增 Go 模組。內嵌 OpenCC 的簡轉繁字典（Apache-2.0，實測三個檔案共約 1.05 MB）。
- 外部服務：啟用後，錄音會送到 Google（Antigravity 或 Gemini API），或經 OpenRouter 送到所選模型的供應商。Antigravity 會消耗使用者的訂閱額度。
