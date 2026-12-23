package ws

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

const taskResumePrompt = "請從目前進度繼續完成這個任務。"

var (
	taskScheduleMu sync.Mutex
	taskLimitsMu   sync.RWMutex
	taskLimits     = taskrules.Limits{Global: 3, PerAgent: 2}
	taskKick       func()
)

// SetTaskLimits 由 server 在啟動時、或設定頁存檔後注入上限。
func SetTaskLimits(limits taskrules.Limits) {
	if limits.Global <= 0 {
		limits.Global = 3
	}
	if limits.PerAgent <= 0 {
		limits.PerAgent = 2
	}
	taskLimitsMu.Lock()
	taskLimits = limits
	taskLimitsMu.Unlock()
}

func currentTaskLimits() taskrules.Limits {
	taskLimitsMu.RLock()
	defer taskLimitsMu.RUnlock()
	return taskLimits
}

// ApplyTaskLimits 更新執行中的上限並立刻重新排程，不必重開。
func ApplyTaskLimits(global, perAgent int) {
	SetTaskLimits(taskrules.Limits{Global: global, PerAgent: perAgent})
	kickTasks()
}

// SetTaskKick 在任務需要重新排程或喚醒會話時呼叫；可為 nil。
func SetTaskKick(fn func()) {
	taskKick = fn
}

func kickTasks() {
	fn := taskKick
	if fn == nil {
		return
	}
	// 呼叫端可能正拿著 dispatchLock；排程送回報時會再拿同一把鎖，必須另開 goroutine。
	go fn()
}

// RequestTaskKick 讓 MCP 等呼叫端在建立任務後觸發排程。
func RequestTaskKick() {
	kickTasks()
}

// NotifyTasksChanged 廣播任務列表變更。
func NotifyTasksChanged(roomID, taskID string) {
	hub.Broadcast(eventsKey, serverMsg{Type: "tasks_changed", RoomID: roomID, TaskID: taskID})
}

// InterruptTaskSession 中斷任務會話並暫停佇列，避免停止後又自動接著跑。
func InterruptTaskSession(database *db.DB, sessionID string) {
	_ = interruptTaskSession(database, sessionID)
}

// interruptTaskSession 送出中斷，並回傳這一輪的 done；沒有進行中或收尾中的回合時回 nil。
// 先暫停佇列再取消，與 #99 相同，避免停止後又自動接著跑。
func interruptTaskSession(database *db.DB, sessionID string) <-chan struct{} {
	if sessionID == "" {
		return nil
	}
	if database != nil {
		_ = database.SetQueuePaused(sessionID, true)
		BroadcastQueue(database, sessionID)
	}
	if _, waiting := permPending(sessionID); waiting || questionPending(sessionID) != nil {
		if !dropStalePrompts(sessionID) {
			taskCancel(sessionID)
		}
	} else {
		taskInterrupt(sessionID)
	}
	return taskTurnDone(sessionID)
}

func taskTurnDone(sessionID string) <-chan struct{} {
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	if e := taskManager.tasks[sessionID]; e != nil {
		return e.done
	}
	if done := taskManager.finishing[sessionID]; done != nil {
		select {
		case <-done:
			delete(taskManager.finishing, sessionID)
			return nil
		default:
			return done
		}
	}
	return nil
}

const taskStopWait = 30 * time.Second

// InterruptTaskSessionAndWait 中斷任務會話，並等到這一輪真正收尾後才返回。
// 只送取消就刪會話，收尾中的回合會寫回已刪資料。先停止或上次等待逾時後再呼叫，仍會等到收尾。
func InterruptTaskSessionAndWait(ctx context.Context, database *db.DB, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return waitTaskTurns(ctx, []<-chan struct{}{interruptTaskSession(database, sessionID)})
}

func waitTaskTurns(ctx context.Context, dones []<-chan struct{}) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, taskStopWait)
		defer cancel()
	}
	for _, done := range dones {
		if done == nil {
			continue
		}
		select {
		case <-done:
		case <-ctx.Done():
			return fmt.Errorf("任務仍在停止，請稍後再試")
		}
	}
	return nil
}

// InterruptRoomTaskSessionsAndWait 先停掉仍在排隊的任務，再對所有任務送中斷，最後一起等收尾。
func InterruptRoomTaskSessionsAndWait(ctx context.Context, database *db.DB, roomID string) error {
	if database == nil || roomID == "" {
		return nil
	}
	tasks, err := database.ListRoomTasks(roomID)
	if err != nil {
		return err
	}
	var dones []<-chan struct{}
	for _, task := range tasks {
		fresh, err := StopQueuedTaskForDelete(database, task)
		if err != nil {
			return err
		}
		if fresh == nil {
			continue
		}
		dones = append(dones, interruptTaskSession(database, fresh.SessionID))
	}
	return waitTaskTurns(ctx, dones)
}

// StopQueuedTaskForDelete 只在任務仍是 queued 時改成 stopped。
// 若排程已把它改成 active，就重新讀一次，讓呼叫端用最新的 session_id 中斷。
func StopQueuedTaskForDelete(database *db.DB, task *db.Task) (*db.Task, error) {
	if database == nil || task == nil {
		return task, nil
	}
	if task.Phase != taskrules.PhaseQueued {
		return task, nil
	}
	stopped, ok, err := database.StopQueuedTask(task.ID)
	if err != nil {
		return nil, err
	}
	if ok {
		return stopped, nil
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	return fresh, nil
}

// HoldTaskTurn 登記一輪尚未收尾的任務，回傳結束該輪的函式。測試用來確認刪除會等到收尾。
func HoldTaskTurn(sessionID string) func() {
	_, cancel := context.WithCancel(context.Background())
	done := taskStartWithDone(sessionID, cancel, 1)
	var once sync.Once
	return func() {
		once.Do(func() {
			taskFinish(sessionID, 1)
			select {
			case <-done:
			default:
				close(done)
			}
			cancel()
		})
	}
}

func noteTaskSessionAttention(database *db.DB, sessionID string) {
	task, err := database.GetTaskBySession(sessionID)
	if err != nil {
		return
	}
	NotifyTasksChanged(task.RoomID, task.ID)
}

func noteTaskSessionIdle(database *db.DB, sessionID, fallback string) {
	task, err := database.GetTaskBySession(sessionID)
	if err != nil {
		return
	}
	if task.Phase == taskrules.PhaseActive {
		text, err := database.LatestAssistantText(sessionID)
		if err != nil {
			slog.Info("[task] 讀取任務回覆失敗", "task", task.ID, "err", err)
		}
		if strings.TrimSpace(text) == "" {
			text = strings.TrimSpace(fallback)
		}
		text = strings.TrimSpace(text)
		if text != "" && text != strings.TrimSpace(task.ResultText) {
			if err := database.SaveTaskResult(task.ID, text); err != nil {
				slog.Info("[task] 寫入任務結果失敗", "task", task.ID, "err", err)
			}
		}
	}
	NotifyTasksChanged(task.RoomID, task.ID)
	kickTasks()
}

// ScheduleTasks 依 taskrules 挑出可開始的排隊任務，改成 active 並把第一則訊息排進會話。
// 回傳需要喚醒的 session id。
func ScheduleTasks(database *db.DB) ([]string, error) {
	taskScheduleMu.Lock()
	defer taskScheduleMu.Unlock()

	all, err := database.ListAllTasks()
	if err != nil {
		return nil, err
	}
	var occupying, waiting []taskrules.Job
	byID := make(map[string]*db.Task, len(all))
	for _, task := range all {
		byID[task.ID] = task
		job := taskrules.Job{ID: task.ID, AgentType: task.AgentType, WorkDir: task.WorkDir, ParallelOK: task.ParallelOK}
		if taskSessionBusy(database, task) {
			occupying = append(occupying, job)
			continue
		}
		switch task.Phase {
		case taskrules.PhaseQueued:
			waiting = append(waiting, job)
		case taskrules.PhaseActive:
			if taskOccupying(database, task) {
				occupying = append(occupying, job)
			}
		}
	}
	started := taskrules.NextToRun(occupying, waiting, currentTaskLimits())
	var wake []string
	for _, job := range started {
		task := byID[job.ID]
		if task == nil {
			continue
		}
		if err := taskrules.Transition(task.Phase, taskrules.PhaseActive); err != nil {
			slog.Info("[task] 略過不合法的開始", "task", task.ID, "err", err)
			continue
		}
		startedTask, ok, err := database.StartQueuedTask(task.ID)
		if err != nil {
			return wake, err
		}
		if !ok {
			continue
		}
		sessionID, err := enqueueTaskStart(database, startedTask)
		if err != nil {
			slog.Error("[task] 啟動任務失敗", "task", task.ID, "err", err)
			_ = database.RequeueActiveTask(task.ID)
			continue
		}
		NotifyTasksChanged(task.RoomID, task.ID)
		if sessionID != "" {
			wake = append(wake, sessionID)
		}
	}
	return wake, nil
}

// RecoverInterruptedTasks 在啟動時處理仍是 active、但會話已閒置的任務。
func RecoverInterruptedTasks(database *db.DB) ([]string, error) {
	active, err := database.ListTasksByPhase(taskrules.PhaseActive)
	if err != nil {
		return nil, err
	}
	var wake []string
	for _, task := range active {
		if task.SessionID == "" {
			continue
		}
		sess, err := database.GetSession(task.SessionID)
		if err != nil {
			continue
		}
		if sess.Status != db.SessionStatusIdle {
			continue
		}
		if strings.TrimSpace(task.ResultText) != "" {
			continue
		}
		n, err := database.CountQueuedMessages(task.SessionID)
		if err != nil {
			return wake, err
		}
		if n > 0 {
			wake = append(wake, task.SessionID)
			continue
		}
		prompt := taskResumePrompt
		hasUser, err := database.SessionHasUserMessage(task.SessionID)
		if err != nil {
			return wake, err
		}
		if !hasUser {
			prompt = buildTaskContext(database, task)
		}
		if strings.TrimSpace(prompt) == "" {
			continue
		}
		if _, err := database.EnqueueMessage(task.SessionID, prompt, ""); err != nil {
			return wake, err
		}
		wake = append(wake, task.SessionID)
		NotifyTasksChanged(task.RoomID, task.ID)
	}
	return wake, nil
}

// TaskSessionsToWake 找出已排入訊息、會話閒置、可以喚醒的任務會話。
func TaskSessionsToWake(database *db.DB) ([]string, error) {
	active, err := database.ListTasksByPhase(taskrules.PhaseActive)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, task := range active {
		if task.SessionID == "" {
			continue
		}
		sess, err := database.GetSession(task.SessionID)
		if err != nil || sess.Status != db.SessionStatusIdle {
			continue
		}
		if strings.TrimSpace(sess.ShellPending) != "" || strings.TrimSpace(sess.PendingDenials) != "" {
			continue
		}
		paused, err := database.QueuePaused(task.SessionID)
		if err != nil || paused {
			continue
		}
		n, err := database.CountQueuedMessages(task.SessionID)
		if err != nil || n == 0 {
			continue
		}
		ids = append(ids, task.SessionID)
	}
	return ids, nil
}

func enqueueTaskStart(database *db.DB, task *db.Task) (string, error) {
	if task.SessionID == "" {
		return "", nil
	}
	n, err := database.CountQueuedMessages(task.SessionID)
	if err != nil {
		return "", err
	}
	if n > 0 {
		_ = database.SetQueuePaused(task.SessionID, false)
		return task.SessionID, nil
	}
	prompt := buildTaskContext(database, task)
	hasUser, err := database.SessionHasUserMessage(task.SessionID)
	if err != nil {
		return "", err
	}
	if hasUser {
		prompt = taskResumePrompt
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = strings.TrimSpace(task.Title)
	}
	if _, err := database.EnqueueMessage(task.SessionID, prompt, ""); err != nil {
		return "", err
	}
	_ = database.SetQueuePaused(task.SessionID, false)
	return task.SessionID, nil
}

func buildTaskContext(database *db.DB, task *db.Task) string {
	agreements, _ := database.RoomMemoText(task.RoomID)
	branch := strings.TrimSpace(task.Branch)
	if branch == "" {
		if b, ok := gitinfo.Branch(task.WorkDir); ok {
			branch = b
		}
	}
	goal := strings.TrimSpace(task.Goal)
	if goal == "" {
		goal = strings.TrimSpace(task.Title)
	}
	userWords := strings.TrimSpace(task.UserText)
	if userWords == "" {
		userWords = goal
	}
	return taskrules.BuildContext(taskrules.ContextPack{
		Goal:             goal,
		UserWords:        userWords,
		ParentConclusion: parentTaskConclusion(database, task),
		Agreements:       agreements,
		WorkDir:          task.WorkDir,
		Branch:           branch,
	})
}

// parentTaskConclusion 在任務開始時讀父任務目前的結論，不複製對話紀錄。
func parentTaskConclusion(database *db.DB, task *db.Task) string {
	if database == nil || task == nil || strings.TrimSpace(task.ParentID) == "" {
		return ""
	}
	parent, err := database.GetTask(task.ParentID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(parent.ResultText)
}

func taskSessionQueued(database *db.DB, sessionID string) bool {
	task, err := database.GetTaskBySession(sessionID)
	return err == nil && task.Phase == taskrules.PhaseQueued
}

func taskSessionBusy(database *db.DB, task *db.Task) bool {
	if task == nil || task.SessionID == "" {
		return false
	}
	if taskIsActive(task.SessionID) {
		return true
	}
	sess, err := database.GetSession(task.SessionID)
	if err != nil {
		return false
	}
	switch sess.Status {
	case db.SessionStatusRunning, db.SessionStatusAwaitingConfirm, db.SessionStatusAwaitingInput, db.SessionStatusAwaitingShellConfirm:
		return true
	}
	return false
}

// taskOccupying：active 且還在跑、等授權，或已開始但還沒寫入結論。
// 只等使用者按「完成」的任務（閒置且已有結果）不佔資料夾。
func taskOccupying(database *db.DB, task *db.Task) bool {
	if task == nil || task.SessionID == "" {
		return false
	}
	if taskIsActive(task.SessionID) {
		return true
	}
	sess, err := database.GetSession(task.SessionID)
	if err != nil {
		return strings.TrimSpace(task.ResultText) == ""
	}
	switch sess.Status {
	case db.SessionStatusRunning, db.SessionStatusAwaitingConfirm, db.SessionStatusAwaitingInput, db.SessionStatusAwaitingShellConfirm:
		return true
	}
	return strings.TrimSpace(task.ResultText) == ""
}
