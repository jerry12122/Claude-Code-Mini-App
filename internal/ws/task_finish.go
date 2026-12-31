package ws

import (
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

// SkippedTask 是沒有收起的主題與原因，讓總管能照實告訴使用者。
type SkippedTask struct {
	TaskID string `json:"task_id"`
	Title  string `json:"title,omitempty"`
	Reason string `json:"reason"`
}

// FinishRoomTasks 讓總管把已回報的主題標為完成並收起。對話保留，使用者可以重新打開；
// 還在跑、在等使用者或排隊中的一律跳過，不會中斷工作。
func FinishRoomTasks(database *db.DB, roomID string, taskIDs []string) (finished []string, skipped []SkippedTask) {
	taskScheduleMu.Lock()
	defer taskScheduleMu.Unlock()
	for _, id := range taskIDs {
		id = strings.TrimSpace(id)
		task, err := database.GetTask(id)
		if err != nil || task.RoomID != roomID {
			skipped = append(skipped, SkippedTask{TaskID: id, Reason: db.ErrTaskNotFound.Error()})
			continue
		}
		if task.Phase == taskrules.PhaseDone {
			finished = append(finished, id)
			continue
		}
		if task.Phase != taskrules.PhaseActive || taskOccupying(database, task) {
			skipped = append(skipped, SkippedTask{TaskID: id, Title: task.Title, Reason: "還沒回報結果，或已經停止"})
			continue
		}
		if _, err := database.UpdateTaskPhaseCAS(id, task.Revision, taskrules.PhaseDone); err != nil {
			skipped = append(skipped, SkippedTask{TaskID: id, Title: task.Title, Reason: err.Error()})
			continue
		}
		_ = database.MarkTaskMembersLeft(id)
		finished = append(finished, id)
		NotifyTasksChanged(roomID, id)
	}
	return finished, skipped
}
