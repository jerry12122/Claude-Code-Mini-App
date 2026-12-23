package api

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

const autoTaskManagerName = "總管"

type taskRoomStats struct {
	NeedsYou int
	Unread   int
	Status   string
	PMID     string
}

func (h *RoomsHandler) taskRoomStats(room *db.RoomSummary) taskRoomStats {
	out := taskRoomStats{Status: room.Status}
	pmID, _ := h.db.RoomPM(room.ID)
	out.PMID = pmID
	statuses := []string{}
	if pmID != "" {
		if session, err := h.db.GetSession(pmID); err == nil {
			statuses = append(statuses, session.Status)
			if session.UnreadCount > 0 {
				out.Unread += session.UnreadCount
			}
			if managerNeedsYou(session.Status) {
				out.NeedsYou++
			}
		}
	}
	tasks, err := h.db.ListRoomTasks(room.ID)
	if err != nil {
		return out
	}
	for _, task := range tasks {
		status := db.SessionStatusIdle
		if task.SessionID != "" {
			if session, err := h.db.GetSession(task.SessionID); err == nil {
				status = session.Status
				statuses = append(statuses, session.Status)
			}
		}
		switch taskrules.ScreenState(task.Phase, status, strings.TrimSpace(task.ResultText) != "") {
		case taskrules.StateNeedsYou:
			out.NeedsYou++
		case taskrules.StateResult:
			out.Unread++
		}
	}
	if len(statuses) > 0 {
		out.Status = aggregateSessionStatus(statuses)
	}
	return out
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
		stats := h.taskRoomStats(r)
		item["needs_you"] = stats.NeedsYou
		item["unread"] = stats.Unread
		item["status"] = stats.Status
		if stats.PMID != "" {
			item["pm_id"] = stats.PMID
		}
	}
	return item
}

// releaseAutoTaskManager 在總管不再屬於任務空間時，讓自動建立且仍叫「總管」的會話帶上空間名稱。
func releaseAutoTaskManager(database *db.DB, sessionID, roomName string) {
	if database == nil || sessionID == "" {
		return
	}
	session, err := database.GetSession(sessionID)
	if err != nil || session.Name != autoTaskManagerName {
		return
	}
	name := autoTaskManagerName
	if roomName = strings.TrimSpace(roomName); roomName != "" {
		name = autoTaskManagerName + " · " + roomName
	}
	_ = database.UpdateSessionName(sessionID, name)
	ws.NotifySessionsChanged()
}
