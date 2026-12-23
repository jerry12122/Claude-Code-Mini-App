package api

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

type taskRoomStats struct {
	NeedsYou int
	Unread   int
	Status   string
	PMID     string
}

func (h *RoomsHandler) taskRoomStats(room *db.RoomSummary) taskRoomStats {
	all, err := taskRoomStatsByID(h.db, room.ID)
	if err != nil {
		return taskRoomStats{Status: room.Status}
	}
	if stats, ok := all[room.ID]; ok {
		return stats
	}
	return taskRoomStats{Status: room.Status}
}

func taskRoomStatsByID(database *db.DB, roomID string) (map[string]taskRoomStats, error) {
	out := map[string]taskRoomStats{}
	managers, err := database.ListTaskRoomManagers(roomID)
	if err != nil {
		return nil, err
	}
	statuses := map[string][]string{}
	for _, manager := range managers {
		stats := out[manager.RoomID]
		stats.PMID = manager.PMID
		statuses[manager.RoomID] = append(statuses[manager.RoomID], manager.Status)
		if manager.UnreadCount > 0 {
			stats.Unread += manager.UnreadCount
		}
		if managerNeedsYou(manager.Status) {
			stats.NeedsYou++
		}
		out[manager.RoomID] = stats
	}
	tasks, err := database.ListOpenTaskRoomSessions(roomID)
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		stats := out[task.RoomID]
		statuses[task.RoomID] = append(statuses[task.RoomID], task.Status)
		switch taskrules.ScreenState(task.Phase, task.Status, strings.TrimSpace(task.ResultText) != "") {
		case taskrules.StateNeedsYou:
			stats.NeedsYou++
		case taskrules.StateResult:
			// 結果還沒看過才算新結果；打開任務會把會話標成已讀。
			if task.UnreadCount > 0 {
				stats.Unread++
			}
		}
		out[task.RoomID] = stats
	}
	for id, stats := range out {
		if list := statuses[id]; len(list) > 0 {
			stats.Status = aggregateSessionStatus(list)
			out[id] = stats
		}
	}
	return out, nil
}

func managerNeedsYou(status string) bool {
	switch strings.ToLower(status) {
	case db.SessionStatusAwaitingConfirm, db.SessionStatusAwaitingInput, db.SessionStatusAwaitingShellConfirm:
		return true
	default:
		return false
	}
}

func aggregateSessionStatus(statuses []string) string {
	best, rankBest := db.SessionStatusIdle, 0
	rank := func(st string) int {
		switch strings.ToLower(st) {
		case db.SessionStatusAwaitingConfirm:
			return 4
		case db.SessionStatusAwaitingInput:
			return 3
		case db.SessionStatusAwaitingShellConfirm:
			return 2
		case db.SessionStatusRunning:
			return 1
		default:
			return 0
		}
	}
	for _, st := range statuses {
		if r := rank(st); r > rankBest {
			rankBest = r
			best = st
		}
	}
	return best
}

func (h *RoomsHandler) managerSessionJSON(pmID string) *db.Session {
	if pmID == "" {
		return nil
	}
	session, err := h.db.GetSession(pmID)
	if err != nil {
		return nil
	}
	if b, ok := gitinfo.Branch(session.WorkDir); ok {
		session.GitBranch = b
	}
	return session
}

func (h *RoomsHandler) roomListItem(r *db.RoomSummary) fiber.Map {
	return h.roomListItemStats(r, nil)
}

func (h *RoomsHandler) roomListItemStats(r *db.RoomSummary, cached map[string]taskRoomStats) fiber.Map {
	ids := r.MemberIDs
	if ids == nil {
		ids = []string{}
	}
	mode := r.Mode
	if mode == "" {
		mode = db.RoomModeWorkroom
	}
	item := fiber.Map{
		"id":            r.ID,
		"name":          r.Name,
		"created_at":    r.CreatedAt,
		"mode":          mode,
		"task_defaults": roomTaskDefaultsJSON(r.TaskDefaults),
		"member_count":  r.MemberCount,
		"status":        r.Status,
		"member_ids":    ids,
	}
	if mode == db.RoomModeTasks {
		stats := taskRoomStats{Status: r.Status}
		if cached != nil {
			if got, ok := cached[r.ID]; ok {
				stats = got
			}
		} else {
			stats = h.taskRoomStats(r)
		}
		item["needs_you"] = stats.NeedsYou
		item["unread"] = stats.Unread
		if stats.Status != "" {
			item["status"] = stats.Status
		}
		if stats.PMID != "" {
			item["pm_id"] = stats.PMID
		}
	}
	return item
}

// releaseAutoTaskManager 在總管不再屬於任務空間時，讓自動建立且仍叫「總管」的會話帶上空間名稱。
func releaseAutoTaskManager(database *db.DB, sessionID, roomName string) {
	if database.ReleaseAutoTaskManager(sessionID, roomName) {
		ws.NotifySessionsChanged()
	}
}
