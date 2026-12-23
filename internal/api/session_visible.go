package api

import "github.com/jerry12122/Claude-Code-Mini-App/internal/db"

// hideTaskSessions 把任務匿名會話與目前的任務空間總管從一般列表拿掉。
// 內部 ListSessions 與 MCP list_sessions 仍看得到總管；換人或刪空間後會自己回到列表。
func hideTaskSessions(database *db.DB, sessions []*db.Session) ([]*db.Session, error) {
	hidden, err := database.TaskSessionIDs()
	if err != nil {
		return nil, err
	}
	managers, err := database.TaskRoomManagerIDs()
	if err != nil {
		return nil, err
	}
	if len(hidden) == 0 && len(managers) == 0 {
		return sessions, nil
	}
	out := make([]*db.Session, 0, len(sessions))
	for _, s := range sessions {
		if _, skip := hidden[s.ID]; skip {
			continue
		}
		if _, skip := managers[s.ID]; skip {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}
