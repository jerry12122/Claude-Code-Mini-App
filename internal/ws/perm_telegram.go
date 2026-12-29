package ws

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// 從 Telegram 通知直接回答回合中途的授權。只處理 askUser 正在等待的請求；
// 回合結束後重跑的授權會放行整個工具，不在這裡處理。

const permCallbackPrefix = "perm:"

// permResultReserve 留給結束後加上的結果行。
const permResultReserve = 64

// permDetail 是授權請求的完整內容。Input 為空代表拿不到完整內容，Telegram 就不給「允許」。
type permDetail struct {
	Name   string
	Input  json.RawMessage
	Review *agent.PermissionReview
}

// permDetailOf 取出 Claude 詢問的內容；一次不只一個工具時視為內容不完整。
func permDetailOf(tools any) permDetail {
	ds, ok := tools.([]agent.PermissionDenial)
	if !ok || len(ds) == 0 {
		return permDetail{}
	}
	if len(ds) > 1 {
		return permDetail{Name: ds[0].ToolName}
	}
	return permDetail{Name: ds[0].ToolName, Input: ds[0].ToolInput, Review: ds[0].Review}
}

// WithTelegramButtons 決定授權通知要不要附按鈕（on），以及能不能給「允許」（allow）。每次通知時才讀。
func WithTelegramButtons(get func() (on, allow bool)) HandlerOption {
	return func(o *handlerOptions) { o.telegramButtons = get }
}

// notifyPermission 通知擁有者有授權在等。開啟按鈕時附上完整內容，並在請求結束後把訊息改成結果。
func (h *wsConn) notifyPermission(pe *pendingPermEntry, detail permDetail) {
	chatID, cfg := h.confirmNotifyID(), h.notifyConfig()
	alert := tg.TaskAlert{SessionName: h.sess.Name, Outcome: tg.OutcomeConfirm}
	on, lockAllows := false, false
	if h.ho.telegramButtons != nil {
		on, lockAllows = h.ho.telegramButtons()
	}
	if !on || h.botToken == "" || chatID == 0 {
		notifyTaskAsync(h.botToken, chatID, cfg, alert)
		return
	}
	text, allow := permMessage(h.sess.Name, detail, lockAllows)
	permOfferTelegram(pe, chatID, allow)
	buttons := []tg.Button{{Text: "拒絕", Data: permCallbackPrefix + pe.id + ":d"}}
	if allow {
		buttons = append([]tg.Button{{Text: "允許一次", Data: permCallbackPrefix + pe.id + ":a"}}, buttons...)
	}
	botToken := h.botToken
	go func() {
		msgID, err := tg.SendButtons(botToken, chatID, text, buttons)
		if err != nil {
			slog.Warn("[tg] 授權按鈕送不出去，改送一般通知", "err", err)
			notifyTaskAsync(botToken, chatID, cfg, alert)
			return
		}
		// 送達前就結束的請求，done 已關閉，會立刻改成結果。
		<-pe.done
		if err := tg.EditText(botToken, chatID, msgID, text+"\n\n"+pe.outcome); err != nil {
			slog.Warn("[tg] 更新授權訊息失敗", "err", err)
		}
	}()
}

// permMessage 組出通知文字，並決定能不能給「允許」：要看得到完整內容，而且沒有啟用 App 鎖定。
func permMessage(session string, d permDetail, lockAllows bool) (text string, allow bool) {
	name := visibleText(strings.TrimSpace(d.Name))
	if name == "" {
		name = "工具"
	}
	head := fmt.Sprintf("⚠️ %s 需要授權\n工具：%s", visibleText(session), name)
	if r := d.Review; r != nil {
		if r.Summary != "" {
			head += "\n\n要做什麼：" + visibleText(r.Summary)
		}
		if r.Reason != "" {
			head += "\n為什麼問你：" + visibleText(r.Reason)
		}
	}
	const noAllow = "\n\n內容無法在這裡完整顯示，請到 App 查看後再允許。"
	content, ok := permContent(d.Input)
	if !ok {
		return clipUnits(head, tg.MaxMessageUnits-permResultReserve-utf16Len(noAllow)) + noAllow, false
	}
	text = head + "\n\n" + content
	if !lockAllows {
		text += "\n\n已啟用 App 鎖定，請到 App 允許。"
	}
	if utf16Len(text) > tg.MaxMessageUnits-permResultReserve {
		return clipUnits(head, tg.MaxMessageUnits-permResultReserve-utf16Len(noAllow)) + noAllow, false
	}
	return text, lockAllows
}

// permContent 依原本的順序列出每個參數。不挑欄位：漏掉一個，使用者就可能放行沒看到的部分。
func permContent(input json.RawMessage) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(input))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return "", false
	}
	var parts []string
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return "", false
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return "", false
		}
		value := compactJSON(raw)
		var s string
		if json.Unmarshal(raw, &s) == nil && len(raw) > 0 && raw[0] == '"' {
			value = s
		}
		parts = append(parts, visibleText(fmt.Sprint(key))+"：\n"+visibleText(value))
	}
	if _, err := dec.Token(); err != nil || len(parts) == 0 {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false
	}
	return strings.Join(parts, "\n\n"), true
}

// visibleText 把控制字元與不可見的格式字元（例如改變文字方向的字元）寫成看得見的代碼，
// 免得畫面上的指令和實際執行的不一樣。
func visibleText(s string) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || r == unicode.ReplacementChar) {
			fmt.Fprintf(&b, "\\u{%x}", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func clipUnits(s string, limit int) string {
	if utf16Len(s) <= limit {
		return s
	}
	n := 0
	for i, r := range s {
		if n += utf16.RuneLen(r); n > limit-1 {
			return s[:i] + "…"
		}
	}
	return s
}

// AnswerTelegramPermission 處理一次按鈕點擊，回傳要顯示給使用者的提示。
// 只認那則通知的收件人，而且目前仍在白名單內；lockAllows 為 false 時不接受「允許」。
func AnswerTelegramPermission(database *db.DB, userID int64, data string, lockAllows bool) string {
	const expired = "這個請求已處理或已失效"
	rest, ok := strings.CutPrefix(data, permCallbackPrefix)
	id, decision, ok2 := strings.Cut(rest, ":")
	if !ok || !ok2 || id == "" || (decision != "a" && decision != "d") {
		return expired
	}
	if allowed, err := database.IsUserAllowed(userID); err != nil || !allowed {
		slog.Warn("[tg] 拒絕不在白名單的授權回覆", "user_id", userID, "err", err)
		return "你不能回答這個請求"
	}
	allow := decision == "a"
	switch permAnswerByID(id, userID, allow, lockAllows) {
	case permAnswerOK:
		if allow {
			return "已允許"
		}
		return "已拒絕"
	case permAnswerForbidden:
		slog.Warn("[tg] 拒絕非收件人的授權回覆", "user_id", userID)
		return "你不能回答這個請求"
	case permAnswerNeedsApp:
		return "請到 App 允許"
	default:
		return expired
	}
}
