package tg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// ErrConflict 表示這個 bot 已設 webhook，或有另一個程式正在接收更新（HTTP 409）。
var ErrConflict = errors.New("telegram: 這個 bot 的更新已由其他程式接收")

// MaxMessageUnits 是單則文字訊息的上限，以 UTF-16 單位計。
const MaxMessageUnits = 4096

// Button 是訊息下方的一顆按鈕；Data 會在按下時原樣傳回，上限 64 位元組。
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// Callback 是一次按鈕點擊。
type Callback struct {
	ID     string
	UserID int64
	Data   string
}

// call 以 JSON 呼叫 Bot API，把 result 解進 out（可為 nil）。
func call(ctx context.Context, botToken, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/bot"+botToken+"/"+method, bytes.NewReader(body))
	if err != nil {
		return checkResponse(method, botToken, nil, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		conflict := err == nil && resp.StatusCode == http.StatusConflict
		err = checkResponse(method, botToken, resp, err)
		if conflict {
			return ErrConflict
		}
		return err
	}
	defer resp.Body.Close()
	var reply struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return checkResponse(method, botToken, nil, err)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(reply.Result, out)
}

const sendTimeout = 30 * time.Second

// SendButtons 傳一則純文字訊息並附上一排按鈕，回傳訊息 ID。
func SendButtons(botToken string, chatID int64, text string, buttons []Button) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	var msg struct {
		ID int64 `json:"message_id"`
	}
	err := call(ctx, botToken, "sendMessage", map[string]any{
		"chat_id":              chatID,
		"text":                 text,
		"link_preview_options": map[string]any{"is_disabled": true},
		"reply_markup":         map[string]any{"inline_keyboard": [][]Button{buttons}},
	}, &msg)
	return msg.ID, err
}

// EditText 改寫一則訊息的文字並拿掉按鈕。
func EditText(botToken string, chatID, messageID int64, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	return call(ctx, botToken, "editMessageText", map[string]any{
		"chat_id":              chatID,
		"message_id":           messageID,
		"text":                 text,
		"link_preview_options": map[string]any{"is_disabled": true},
		"reply_markup":         map[string]any{"inline_keyboard": [][]Button{}},
	}, nil)
}

// AnswerCallback 結束按鈕的等待狀態，並顯示一句提示。
func AnswerCallback(ctx context.Context, botToken, callbackID, text string) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	return call(ctx, botToken, "answerCallbackQuery", map[string]any{"callback_query_id": callbackID, "text": text}, nil)
}

// PollCallbacks 等待按鈕點擊，最多 wait；回傳下一次要帶的 offset。只訂閱按鈕，收不到一般訊息。
func PollCallbacks(ctx context.Context, botToken string, offset int64, wait time.Duration) ([]Callback, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, wait+10*time.Second)
	defer cancel()
	var updates []struct {
		ID    int64 `json:"update_id"`
		Query *struct {
			ID   string `json:"id"`
			Data string `json:"data"`
			From struct {
				ID int64 `json:"id"`
			} `json:"from"`
		} `json:"callback_query"`
	}
	err := call(ctx, botToken, "getUpdates", map[string]any{
		"offset": offset, "timeout": int(wait / time.Second), "allowed_updates": []string{"callback_query"},
	}, &updates)
	if err != nil {
		return nil, offset, err
	}
	var out []Callback
	for _, u := range updates {
		offset = max(offset, u.ID+1)
		if u.Query != nil {
			out = append(out, Callback{ID: u.Query.ID, UserID: u.Query.From.ID, Data: u.Query.Data})
		}
	}
	return out, offset, nil
}
