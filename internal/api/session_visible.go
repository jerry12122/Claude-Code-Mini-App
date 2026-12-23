package api

import "github.com/jerry12122/Claude-Code-Mini-App/internal/db"

// hideTaskSessions 把任務匿名會話從一般列表拿掉；內部 ListSessions 仍看得到，git 忙碌檢查才不會漏。
func hideTaskSessions(database *db.DB, sessions []*db.Session) ([]*db.Session, error) {
	hidden, err := database.TaskSessionIDs()
	if err != nil {
		return nil, err
	}
	if len(hidden) == 0 {
		return sessions, nil
	}
	out := make([]*db.Session, 0, len(sessions))
	for _, s := range sessions {
		if _, skip := hidden[s.ID]; skip {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}
