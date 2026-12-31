package ws

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

var (
	ErrTaskContinueEmpty = errors.New("請寫要接著做什麼")
	ErrTaskContinueLong  = errors.New("要接著做的內容最多 4000 個字")
	ErrTaskContinuePerm  = errors.New("這個主題的權限比總管高，請使用者直接在主題裡說")
)

// ContinueRoomTask 讓總管把後續工作交回同一個主題的原對話。呼叫端負責在成功後排程。
// 閒置的主題退回排隊而不直接喚醒，才會遵守同資料夾一次一個與同時執行上限。
func ContinueRoomTask(database *db.DB, roomID, taskID, text string) (*db.Task, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ErrTaskContinueEmpty
	}
	if utf8.RuneCountInString(text) > taskGoalMaxRunes {
		return nil, ErrTaskContinueLong
	}
	// 改階段與排入訊息之間不可讓排程插進來，否則會先送出通用的「繼續」。
	taskScheduleMu.Lock()
	defer taskScheduleMu.Unlock()

	task, err := database.GetTask(strings.TrimSpace(taskID))
	if err != nil {
		return nil, err
	}
	if task.RoomID != roomID || task.SessionID == "" {
		return nil, db.ErrTaskNotFound
	}
	session, err := database.GetSession(task.SessionID)
	if err != nil {
		return nil, err
	}
	perm := agent.NormalizePermissionMode(session.AgentType, session.PermissionMode)
	if capManagerTaskPermission(database, roomID, session.AgentType, perm) != perm {
		return nil, ErrTaskContinuePerm
	}

	queued, err := database.CountQueuedMessages(task.SessionID)
	if err != nil {
		return nil, err
	}
	hasUser, err := database.SessionHasUserMessage(task.SessionID)
	if err != nil {
		return nil, err
	}
	// 佇列已有訊息時，開始主題不會再補目標；還沒開始過就要在這裡一起帶上。
	if queued == 0 && !hasUser {
		text = buildTaskContext(database, task) + "\n\n補充：\n" + text
	}

	waiting := task.Phase == taskrules.PhaseQueued || (task.Phase == taskrules.PhaseActive && taskOccupying(database, task))
	if !waiting {
		if _, err := database.SetTaskPhase(task.ID, taskrules.PhaseQueued); err != nil {
			return nil, err
		}
	}
	if _, err := database.EnqueueMessage(task.SessionID, text, ""); err != nil {
		if !waiting {
			_, _ = database.SetTaskPhase(task.ID, task.Phase)
		}
		return nil, err
	}
	if !waiting {
		if err := database.ClearTaskResult(task.ID); err != nil {
			return nil, err
		}
		if err := database.RejoinTaskMembers(task.ID); err != nil {
			return nil, err
		}
	}
	NotifyTasksChanged(roomID, task.ID)
	return database.GetTask(task.ID)
}
