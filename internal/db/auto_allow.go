package db

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const (
	// AutoAllowStoreMax 是畫面保存的單筆內容上限（字元）。
	AutoAllowStoreMax = 20000
	// AutoAllowGuestMax 是分享訪客能拿到的單筆內容上限（字元）。
	AutoAllowGuestMax  = 200
	autoAllowTruncMark = "\n…（內容超過 20,000 字，已截斷）"
)

// AutoAllow 是一次自動允許的稽核紀錄，與回覆正文分開存放。
type AutoAllow struct {
	Note    string `json:"note,omitempty"` // 為什麼可以不問就放行
	Tool    string `json:"tool"`
	Content string `json:"content"`
	At      string `json:"at"`
}

func decodeAutoAllows(raw string) []AutoAllow {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []AutoAllow
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func encodeAutoAllows(items []AutoAllow) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func autoAllowsPresent(raw string) bool {
	return len(decodeAutoAllows(raw)) > 0
}

// TruncateAutoAllowStore 把單筆內容截到畫面保存上限，超過時在尾端寫明。
func TruncateAutoAllowStore(content string) string {
	if utf8.RuneCountInString(content) <= AutoAllowStoreMax {
		return content
	}
	runes := []rune(content)
	return string(runes[:AutoAllowStoreMax]) + autoAllowTruncMark
}

func truncateRunesMax(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// TruncateAutoAllowsForGuest 複製紀錄並把每筆內容截到訪客上限，不改資料庫原文。
func TruncateAutoAllowsForGuest(items []AutoAllow) []AutoAllow {
	if len(items) == 0 {
		return items
	}
	out := make([]AutoAllow, len(items))
	for i, item := range items {
		item.Content = truncateRunesMax(item.Content, AutoAllowGuestMax)
		item.Note = truncateRunesMax(item.Note, AutoAllowGuestMax)
		out[i] = item
	}
	return out
}

// TruncateMessagesAutoAllowsForGuest 就地截斷訊息列上的自動允許內容，供訪客 HTTP／同步使用。
func TruncateMessagesAutoAllowsForGuest(msgs []*Message) {
	for _, m := range msgs {
		if m == nil {
			continue
		}
		m.AutoAllows = TruncateAutoAllowsForGuest(m.AutoAllows)
	}
}

// AppendMessageAutoAllow 把一筆自動允許紀錄附加到指定訊息，回傳附加後的完整清單。
func (db *DB) AppendMessageAutoAllow(msgID int64, rec AutoAllow) ([]AutoAllow, error) {
	rec.Content = TruncateAutoAllowStore(rec.Content)
	var raw string
	if err := db.QueryRow(`SELECT COALESCE(auto_allows, '[]') FROM messages WHERE id = ?`, msgID).Scan(&raw); err != nil {
		return nil, err
	}
	items := decodeAutoAllows(raw)
	items = append(items, rec)
	if _, err := db.Exec(`UPDATE messages SET auto_allows = ? WHERE id = ?`, encodeAutoAllows(items), msgID); err != nil {
		return nil, err
	}
	return items, nil
}

// MessageContent 讀取訊息目前正文，供自動允許判斷是否要補段落分隔。
func (db *DB) MessageContent(msgID int64) (string, error) {
	var content string
	err := db.QueryRow(`SELECT COALESCE(content, '') FROM messages WHERE id = ?`, msgID).Scan(&content)
	return content, err
}

// MessageAutoAllows 讀取訊息上已保存的自動允許紀錄。
func (db *DB) MessageAutoAllows(msgID int64) ([]AutoAllow, error) {
	var raw string
	if err := db.QueryRow(`SELECT COALESCE(auto_allows, '[]') FROM messages WHERE id = ?`, msgID).Scan(&raw); err != nil {
		return nil, err
	}
	return decodeAutoAllows(raw), nil
}
