package ws

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

// FlushDueTaskReports 從資料庫撈未回報結果：同空間最早一筆已滿 3 秒就合成一則送出。
// 不靠記憶體批次，重啟、視窗內改結論、交付失敗都能在下一次 tick 重試。
func FlushDueTaskReports(database *db.DB, now time.Time) []string {
	if database == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	tasks, err := database.ListUnreportedTaskResults()
	if err != nil {
		slog.Error("[task] 讀取未回報結果失敗", "err", err)
		return nil
	}
	byRoom := map[string][]*db.Task{}
	var rooms []string
	for _, task := range tasks {
		if _, ok := byRoom[task.RoomID]; !ok {
			rooms = append(rooms, task.RoomID)
		}
		byRoom[task.RoomID] = append(byRoom[task.RoomID], task)
	}
	var managers []string
	seen := map[string]struct{}{}
	for _, roomID := range rooms {
		items := byRoom[roomID]
		if !taskReportsDue(items, now) {
			continue
		}
		if pm := deliverTaskReports(database, roomID, items); pm != "" {
			if _, ok := seen[pm]; !ok {
				seen[pm] = struct{}{}
				managers = append(managers, pm)
			}
		}
	}
	return managers
}

func taskReportsDue(tasks []*db.Task, now time.Time) bool {
	if len(tasks) == 0 {
		return false
	}
	earliest := parseTaskResultAt(tasks[0].ResultAt, now)
	for _, task := range tasks[1:] {
		at := parseTaskResultAt(task.ResultAt, now)
		if at.Before(earliest) {
			earliest = at
		}
	}
	return now.Sub(earliest) >= taskrules.DefaultReportWindow
}

func deliverTaskReports(database *db.DB, roomID string, tasks []*db.Task) string {
	if len(tasks) == 0 {
		return ""
	}
	pm, err := EnsureTaskRoomManager(database, roomID)
	if err != nil || pm == "" {
		slog.Error("[task] 找不到總管，回報暫緩", "room", roomID, "err", err)
		return ""
	}
	text := formatTaskReportMessage(tasks)
	if strings.TrimSpace(text) == "" {
		return ""
	}
	stamps := make([]db.TaskReportStamp, 0, len(tasks))
	for _, task := range tasks {
		stamps = append(stamps, db.TaskReportStamp{ID: task.ID, Revision: task.Revision, ResultAt: task.ResultAt})
	}
	if err := database.DeliverTaskReports(pm, roomID, text, stamps); err != nil {
		slog.Error("[task] 回報寫入總管佇列失敗，下次再送", "room", roomID, "err", err)
		return ""
	}
	BroadcastQueue(database, pm)
	return pm
}

func formatTaskReportMessage(tasks []*db.Task) string {
	var b strings.Builder
	if len(tasks) == 1 {
		b.WriteString("任務結果：\n")
	} else {
		fmt.Fprintf(&b, "任務結果（%d 筆，已合併）：\n", len(tasks))
	}
	for _, task := range tasks {
		title := task.ID
		if strings.TrimSpace(task.Title) != "" {
			title = task.Title
		}
		fmt.Fprintf(&b, "- 「%s」：%s\n", title, strings.TrimSpace(task.ResultText))
	}
	b.WriteString("\n請回使用者或再派工，然後結束這一輪。不要等待或輪詢任務。")
	return b.String()
}

func parseTaskResultAt(raw string, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return t
		}
	}
	return fallback
}
