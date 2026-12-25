package tg

import (
	"net/http"
	"net/url"
	"strconv"
)

// Notify 透過 Bot API 傳送 Markdown 訊息給指定使用者。
func Notify(botToken string, chatID int64, text string) error {
	if botToken == "" || chatID == 0 {
		return nil
	}
	if len(text) > 4096 {
		text = text[:4090] + "…"
	}
	resp, err := http.PostForm(apiBase+"/bot"+botToken+"/sendMessage", url.Values{
		"chat_id":    {strconv.FormatInt(chatID, 10)},
		"text":       {text},
		"parse_mode": {"Markdown"},
	})
	return checkResponse("sendMessage", botToken, resp, err)
}
