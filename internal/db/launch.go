package db

import (
	"strings"
)

// RecentConversation 回傳最近的使用者與 agent 訊息（舊到新），給切換後重開的第一輪當摘錄。
func (db *DB) RecentConversation(sessionID string, limit int) ([]*Message, error) {
	msgs, err := db.ListMessagesQuery(MessageQuery{SessionID: sessionID, Limit: limit * 3, IncludeResult: true})
	if err != nil {
		return nil, err
	}
	out := make([]*Message, 0, limit)
	for i := len(msgs) - 1; i >= 0 && len(out) < limit; i-- {
		m := msgs[i]
		if (m.Role == "user" || m.Role == "claude") && m.Status == MessageStatusDone && strings.TrimSpace(m.Content) != "" {
			out = append(out, m)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
