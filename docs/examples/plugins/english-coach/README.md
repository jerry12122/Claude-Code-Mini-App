# english-coach

送出英文 prompt 後，在輸入框上方顯示文法問題、更適合的單字（附中文意思）和改好的句子。原文照常送出，不會被修改。

## 需要

- Python 3
- 已登入的 `claude` CLI（建議由它產生，會用到你的額度）

## 安裝

把整個資料夾複製到 MINIAPP 伺服器工作目錄的 `plugins/english-coach/`，到「設定 → 外掛」開啟。

這也是一個 Claude Code plugin，可以用 `claude --plugin-dir <資料夾>` 載入。只裝一邊就好：兩邊都裝，Claude 會話會執行兩次。
在 Claude Code 裡它會先跑完才送出訊息，所以每則英文會多等幾秒；在 MINIAPP 不會。

## 調整

| 想改什麼 | 改哪裡 |
|---|---|
| 顯示的內容、順序、語氣、語言 | `instruction.txt` |
| 哪些訊息要跳過 | `coach.py` 的 `should_check` |
| 使用的模型 | `coach.py` 的 `MODEL` |

存檔後下一則訊息就生效，不必重啟。

以下訊息不會呼叫模型：`/` 開頭、含中日韓文字、少於三個英文單字。

## 測試

```
python test_coach.py
```
