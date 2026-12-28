# english-coach

送出英文 prompt 後，在輸入框上方顯示文法問題、更適合的單字（附中文意思）和改好的句子。原文照常送出，不會被修改。

## 需要

- Python 3
- `claude`、`codex`、`agy` 至少一個已安裝並登入（建議由它產生，會用到它的額度）

伺服器上有哪個就用哪個，和你在哪一種會話打字無關。依 `claude` → `codex` → `agy` 的順序試，沒裝或失敗（沒登入、模型下架、太久沒回覆）就換下一個，全部不行時面板會列出各家的原因。
實測 `claude` 約 3 秒，`codex` 約 8 到 10 秒，`agy` 約 16 到 40 秒。沒有支援 Cursor 和 Kiro。

## 安裝

把整個資料夾複製到 MINIAPP 伺服器工作目錄的 `plugins/english-coach/`，到「設定 → 外掛」開啟。

這也是一個 Claude Code plugin，可以用 `claude --plugin-dir <資料夾>` 載入。只裝一邊就好：兩邊都裝，Claude 會話會執行兩次。
在 Claude Code 裡它會先跑完才送出訊息，所以每則英文會多等幾秒；在 MINIAPP 不會。

## 調整

| 想改什麼 | 改哪裡 |
|---|---|
| 顯示的內容、順序、語氣、語言 | `instruction.txt` |
| 哪些訊息要跳過 | `coach.py` 的 `should_check` |
| 用哪一家、先後順序 | `coach.py` 的 `AGENTS` |
| `claude` 使用的模型 | `coach.py` 的 `MODEL` |
| 每一家最多等多久 | `coach.py` 的 `LIMITS`，總和要小於 `hooks/hooks.json` 的 `timeout` |

存檔後下一則訊息就生效，不必重啟。

以下訊息不會呼叫模型：`/` 開頭、含中日韓文字、少於三個英文單字。

## 測試

```
python test_coach.py          # 檢查程式流程，不呼叫模型
python test_coach.py --live   # 用三句固定英文實際問每一家已安裝的 CLI
```

換模型或更新 CLI 後跑一次 `--live`：它會檢查該改的有改、正確的句子不顯示、回覆格式正確。需要先登入，會用到額度。
模型每次回答略有不同，偶爾一項失敗時先再跑一次。
