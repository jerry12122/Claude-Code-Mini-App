package tg

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// apiBase 只有測試會改。
var apiBase = "https://api.telegram.org"

// SendDocument 以文件訊息傳一個檔案（不壓縮、保留檔名）；caption 是純文字。
func SendDocument(botToken string, chatID int64, name string, data []byte, caption string) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	if caption != "" {
		_ = w.WriteField("caption", caption)
	}
	part, err := w.CreateFormFile("document", name)
	if err != nil {
		return err
	}
	_, _ = part.Write(data)
	if err := w.Close(); err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Post(apiBase+"/bot"+botToken+"/sendDocument", w.FormDataContentType(), &body)
	return checkResponse("sendDocument", botToken, resp, err)
}

// checkResponse 把傳送結果轉成錯誤。net/http 的錯誤帶完整網址，網址裡有 token，一律先換掉。
func checkResponse(method, botToken string, resp *http.Response, err error) error {
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil
		}
		reply, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		err = fmt.Errorf("telegram %s HTTP %d: %s", method, resp.StatusCode, reply)
	}
	return errors.New(strings.ReplaceAll(err.Error(), botToken, "<bot-token>"))
}
