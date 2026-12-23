package ws

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

var (
	taskReportMu      sync.Mutex
	taskReportBatches = map[string]*taskrules.ReportBatch{}
	taskReportQueued  = map[string]struct{}{}
)

// QueueTaskReport 把一筆任務結果放進該空間的 3 秒合併視窗。
func QueueTaskReport(database *db.DB, task *db.Task, now time.Time) {
	if database == nil || task == nil || strings.TrimSpace(task.ResultText) == "" || task.Reported {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	at := parseTaskResultAt(task.ResultAt, now)
	taskReportMu.Lock()
	if _, seen := taskReportQueued[task.ID]; seen {
		taskReportMu.Unlock()
		return
	}
	batch := taskReportBatches[task.RoomID]
	if batch == nil {
		batch = taskrules.NewReportBatch(taskrules.DefaultReportWindow)
		taskReportBatches[task.RoomID] = batch
	}
	flushed := batch.Add(taskrules.Report{TaskID: task.ID, Text: task.ResultText, At: at}, now)
	taskReportQueued[task.ID] = struct{}{}
	taskReportMu.Unlock()
	if len(flushed) > 0 {
		deliverTaskReports(database, task.RoomID, flushed)
	}
}

// RecoverUnreportedTaskResults 在啟動時把尚未送出的結果重新放進合併視窗。
func RecoverUnreportedTaskResults(database *db.DB, now time.Time) {
	if database == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	tasks, err := database.ListUnreportedTaskResults()
	if err != nil {
		slog.Error("[task] 讀取未回報結果失敗", "err", err)
		return
	}
	for _, task := range tasks {
		QueueTaskReport(database, task, now)
	}
}

// FlushDueTaskReports 交出已到期的合併回報，回傳這次有收到新回報的總管 session。
func FlushDueTaskReports(database *db.DB, now time.Time) []string {
	if database == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	taskReportMu.Lock()
	type due struct {
		roomID string
		items  []taskrules.Report
	}
	var ready []due
	for roomID, batch := range taskReportBatches {
		if items := batch.FlushDue(now); len(items) > 0 {
			ready = append(ready, due{roomID: roomID, items: items})
		}
	}
	taskReportMu.Unlock()
	var managers []string
	seen := map[string]struct{}{}
	for _, item := range ready {
		if pm := deliverTaskReports(database, item.roomID, item.items); pm != "" {
			if _, ok := seen[pm]; !ok {
				seen[pm] = struct{}{}
				managers = append(managers, pm)
			}
		}
	}
	return managers
}

func deliverTaskReports(database *db.DB, roomID string, reports []taskrules.Report) string {
	if len(reports) == 0 {
		return ""
	}
	pm, err := EnsureTaskRoomManager(database, roomID)
	if err != nil || pm == "" {
		slog.Error("[task] 找不到總管，回報暫緩", "room", roomID, "err", err)
		unqueueTaskReports(reports)
		return ""
	}
	text := formatTaskReportMessage(database, reports)
	if strings.TrimSpace(text) == "" {
		return ""
	}
	if _, err := database.EnqueueMessage(pm, text, db.TaskReportAuthorPref+roomID); err != nil {
		slog.Error("[task] 回報寫入總管佇列失敗", "room", roomID, "err", err)
		unqueueTaskReports(reports)
		return ""
	}
	ids := make([]string, 0, len(reports))
	for _, report := range reports {
		ids = append(ids, report.TaskID)
	}
	if err := database.MarkTasksReported(ids); err != nil {
		slog.Error("[task] 標記已回報失敗", "room", roomID, "err", err)
	}
	taskReportMu.Lock()
	for _, id := range ids {
		delete(taskReportQueued, id)
	}
	taskReportMu.Unlock()
	BroadcastQueue(database, pm)
	return pm
}

func unqueueTaskReports(reports []taskrules.Report) {
	taskReportMu.Lock()
	defer taskReportMu.Unlock()
	for _, report := range reports {
		delete(taskReportQueued, report.TaskID)
	}
}

func formatTaskReportMessage(database *db.DB, reports []taskrules.Report) string {
	var b strings.Builder
	if len(reports) == 1 {
		b.WriteString("任務結果：\n")
	} else {
		fmt.Fprintf(&b, "任務結果（%d 筆，已合併）：\n", len(reports))
	}
	for _, report := range reports {
		title := report.TaskID
		if task, err := database.GetTask(report.TaskID); err == nil && strings.TrimSpace(task.Title) != "" {
			title = task.Title
		}
		fmt.Fprintf(&b, "- 「%s」：%s\n", title, strings.TrimSpace(report.Text))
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

func resetTaskReportsForTest() {
	taskReportMu.Lock()
	defer taskReportMu.Unlock()
	taskReportBatches = map[string]*taskrules.ReportBatch{}
	taskReportQueued = map[string]struct{}{}
}
