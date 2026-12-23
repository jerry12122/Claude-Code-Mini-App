package ws

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

// taskReportSteering 避免同一個總管在等插話 Ack 時被下一次排程再送一批。
var taskReportSteering sync.Map

// taskReportSteerAfterRead 讓測試在讀完 stamps、標記已回報之前插入這一輪結束。
var (
	taskReportSteerMu        sync.Mutex
	taskReportSteerAfterRead func(sessionID string)
)

func setTaskReportSteerAfterRead(fn func(sessionID string)) {
	taskReportSteerMu.Lock()
	taskReportSteerAfterRead = fn
	taskReportSteerMu.Unlock()
}

func runTaskReportSteerAfterRead(sessionID string) {
	taskReportSteerMu.Lock()
	fn := taskReportSteerAfterRead
	taskReportSteerMu.Unlock()
	if fn != nil {
		fn(sessionID)
	}
}

type pendingSteerReport struct {
	msgID int64
	uuid  string
}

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
	held, err := database.TaskReportHeld(pm)
	if err != nil {
		slog.Error("[task] 讀取回報暫停失敗", "session", pm, "err", err)
		return ""
	}
	if held {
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

	dl := dispatchLock(pm)
	dl.Lock()
	if err := database.TaskReportStampsMatch(roomID, stamps); err != nil {
		dl.Unlock()
		return ""
	}
	sess, err := database.GetSession(pm)
	if err != nil || sess == nil {
		dl.Unlock()
		slog.Error("[task] 讀取總管失敗，回報暫緩", "session", pm, "err", err)
		return ""
	}
	if _, steering := taskReportSteering.Load(pm); steering {
		dl.Unlock()
		return ""
	}
	d := &sessionDispatcher{database: database, sessionID: pm}
	if d.canSteerNow() {
		if _, loaded := taskReportSteering.LoadOrStore(pm, struct{}{}); loaded {
			dl.Unlock()
			return ""
		}
		raw, err := json.Marshal(stamps)
		if err != nil {
			taskReportSteering.Delete(pm)
			dl.Unlock()
			return ""
		}
		box := lookupSteerInbox(pm)
		if box == nil || box.turn == nil || box.closed.Load() {
			taskReportSteering.Delete(pm)
			dl.Unlock()
			return ""
		}
		msg, err := box.turn.beginTaskReportSteer(text, db.TaskReportAuthorPref+roomID, string(raw))
		if err != nil {
			taskReportSteering.Delete(pm)
			dl.Unlock()
			slog.Error("[task] 回報插話寫入失敗，下次再送", "room", roomID, "err", err)
			return ""
		}
		dl.Unlock()
		go finishTaskReportSteer(database, pm, roomID, box, msg, text, stamps)
		return ""
	}
	if managerReportMustWait(sess, pm) {
		dl.Unlock()
		return ""
	}
	paused, err := database.QueuePaused(pm)
	if err != nil {
		dl.Unlock()
		return ""
	}
	if err := database.DeliverTaskReports(pm, roomID, text, stamps); err != nil {
		dl.Unlock()
		slog.Error("[task] 回報寫入總管佇列失敗，下次再送", "room", roomID, "err", err)
		return ""
	}
	dl.Unlock()
	BroadcastQueue(database, pm)
	if paused {
		return ""
	}
	return pm
}

// managerReportMustWait：等授權、等回答、收尾中，或這一輪還在跑但不能插話時先不送。
func managerReportMustWait(sess *db.Session, pm string) bool {
	if sess == nil {
		return true
	}
	if taskIsActive(pm) || runNowPending(pm) != nil {
		return true
	}
	if _, permission := permPending(pm); permission || questionPending(pm) != nil {
		return true
	}
	if strings.TrimSpace(sess.PendingDenials) != "" || strings.TrimSpace(sess.ShellPending) != "" {
		return true
	}
	if shellTaskActive(pm) || peekShellPending(pm) != nil {
		return true
	}
	switch sess.Status {
	case db.SessionStatusIdle:
		return false
	default:
		return true
	}
}

func finishTaskReportSteer(database *db.DB, pm, roomID string, box *steerInbox, msg *db.Message, text string, stamps []db.TaskReportStamp) {
	defer taskReportSteering.Delete(pm)
	defer kickTasks()
	if msg == nil {
		return
	}
	prompt := "[" + db.RoomMessageAuthor(db.TaskReportAuthorPref+roomID) + "] " + text
	started := &atomic.Bool{}
	phase := &atomic.Int32{}
	writtenUUID := ""
	if err := deliverSteer(box, prompt, started, phase, &writtenUUID); err != nil {
		if delErr := database.DeleteImageMessage(pm, msg.ID, nil); delErr != nil {
			slog.Info("[task] 撤回未送出的回報插話", "session", pm, "err", delErr)
		}
		slog.Info("[task] 回報插話失敗，保持未回報", "session", pm, "err", err)
		return
	}
	left, err := database.MessageReportStamps(pm, msg.ID)
	if err != nil {
		slog.Info("[task] 讀取插話回報紀錄失敗", "session", pm, "err", err)
		return
	}
	if len(left) == 0 {
		// 這一輪已結束並清掉紀錄，不能再標成已回報。
		return
	}
	runTaskReportSteerAfterRead(pm)
	dl := dispatchLock(pm)
	dl.Lock()
	if err := database.MarkTaskReports(roomID, stamps); err != nil {
		slog.Info("[task] 插話已送出但標記已回報失敗", "session", pm, "err", err)
		dl.Unlock()
		return
	}
	dl.Unlock()
	left, err = database.MessageReportStamps(pm, msg.ID)
	if err != nil {
		slog.Info("[task] 讀取插話回報紀錄失敗", "session", pm, "err", err)
		return
	}
	if len(left) == 0 {
		// 標記期間這一輪已結束並清掉紀錄；replay 還沒登記，空的就代表沒人會再確認。
		if err := database.UnmarkTaskReports(stamps); err != nil {
			slog.Error("[task] 這一輪已結束，插話回報改回未送失敗", "session", pm, "err", err)
		}
		return
	}
	if box.turn != nil && box.turn.h != nil && box.turn.h.agentType == agent.TypeClaude {
		box.turn.registerSteerReport(msg.ID, writtenUUID)
		return
	}
	if err := database.ClearMessageReportStamps(pm, msg.ID); err != nil {
		slog.Info("[task] 清除插話回報紀錄失敗", "session", pm, "err", err)
	}
}

// notifyTaskPrompt：這一輪若是任務回報觸發，Telegram 只寫短句，不貼整段回報。
func notifyTaskPrompt(database *db.DB, sessionID string, userMsgID int64, prompt string) string {
	if taskReportTriggered(database, sessionID, userMsgID, prompt) {
		return "任務結果"
	}
	return prompt
}

// accountSwitchResend：額度接手要把看得懂的指示帶去新會話，不能只帶 Telegram 短句。
func accountSwitchResend(database *db.DB, sessionID string, userMsgID int64, prompt string) string {
	if taskReportTriggered(database, sessionID, userMsgID, prompt) {
		return "請讀前面的任務結果，回覆使用者或再派工"
	}
	return prompt
}

func taskReportTriggered(database *db.DB, sessionID string, userMsgID int64, prompt string) bool {
	if database != nil && userMsgID > 0 {
		if m, err := database.MessageByID(sessionID, userMsgID); err == nil && db.IsTaskReportAuthor(m.Author) {
			return true
		}
	}
	return strings.Contains(prompt, "任務結果") && strings.Contains(prompt, "請回使用者或再派工")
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

func loadTaskReportStamps(database *db.DB, sessionID string, userMsgID int64) []db.TaskReportStamp {
	if database == nil || userMsgID <= 0 {
		return nil
	}
	stamps, err := database.MessageReportStamps(sessionID, userMsgID)
	if err != nil {
		slog.Info("[task] 讀取進行中回報失敗", "session", sessionID, "err", err)
		return nil
	}
	return stamps
}

func releaseTaskReportHold(database *db.DB, sessionID string) {
	if database == nil || sessionID == "" {
		return
	}
	if err := database.ClearTaskReportHold(sessionID); err != nil {
		slog.Info("[task] 解除回報暫停失敗", "session", sessionID, "err", err)
		return
	}
	kickTasks()
}

// RecoverUnconfirmedTaskReports 啟動時把不在佇列、也還沒確認的回報改回未回報。
func RecoverUnconfirmedTaskReports(database *db.DB) error {
	if database == nil {
		return nil
	}
	return database.RecoverUnconfirmedTaskReports()
}

// noteNonClaudePromptProgress：沒有 replay 的 agent 以開始產出內容視為已讀到 prompt。
// Claude 只認 replay，因為 hook 可能在讀 stdin 前就先寫 stdout。
func (t *runTurn) noteNonClaudePromptProgress() {
	if t.h != nil && t.h.agentType == agent.TypeClaude {
		return
	}
	t.notePromptConfirmed()
}

func (t *runTurn) notePromptReplay(uuid string) {
	if t.replaySeen == nil {
		t.replaySeen = map[string]struct{}{}
	}
	first := !t.promptConfirmed
	if uuid != "" {
		t.replaySeen[uuid] = struct{}{}
	} else if !first {
		t.emptySteerReplays++
	}
	if first {
		t.notePromptConfirmed()
	}
	if uuid != "" {
		t.confirmSteerReplayLocked(uuid)
		return
	}
	if !first && t.confirmNextPendingSteerLocked() {
		t.emptySteerReplays--
	}
}

func (t *runTurn) notePromptConfirmed() {
	if t.promptConfirmed {
		return
	}
	t.promptConfirmed = true
	if len(t.reportStamps) == 0 {
		return
	}
	if err := t.h.database.ClearMessageReportStamps(t.h.sessionID, t.userMsgID); err != nil {
		slog.Info("[task] 清除進行中回報失敗", "session", t.h.sessionID, "err", err)
	}
	if err := t.h.database.ClearTaskReportInflight(t.h.sessionID); err != nil {
		slog.Info("[task] 清除進行中回報失敗", "session", t.h.sessionID, "err", err)
	}
}

func (t *runTurn) registerSteerReport(msgID int64, uuid string) {
	if t == nil || msgID <= 0 {
		return
	}
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	if uuid != "" {
		if _, ok := t.replaySeen[uuid]; ok {
			t.clearSteerReportLocked(msgID)
			return
		}
	} else if t.emptySteerReplays > 0 {
		t.emptySteerReplays--
		t.clearSteerReportLocked(msgID)
		return
	}
	t.pendingSteers = append(t.pendingSteers, pendingSteerReport{msgID: msgID, uuid: uuid})
}

func (t *runTurn) confirmSteerReplayLocked(uuid string) {
	kept := t.pendingSteers[:0]
	for _, item := range t.pendingSteers {
		if item.uuid == uuid {
			t.clearSteerReportLocked(item.msgID)
			continue
		}
		kept = append(kept, item)
	}
	t.pendingSteers = kept
}

func (t *runTurn) confirmNextPendingSteerLocked() bool {
	if len(t.pendingSteers) == 0 {
		return false
	}
	item := t.pendingSteers[0]
	t.pendingSteers = t.pendingSteers[1:]
	t.clearSteerReportLocked(item.msgID)
	return true
}

func (t *runTurn) clearSteerReportLocked(msgID int64) {
	if t.h == nil || t.h.database == nil {
		return
	}
	if err := t.h.database.ClearMessageReportStamps(t.h.sessionID, msgID); err != nil {
		slog.Info("[task] 清除插話回報紀錄失敗", "session", t.h.sessionID, "err", err)
	}
}

func (t *runTurn) requeueUnconfirmedTaskReport() {
	if t == nil || t.h == nil {
		return
	}
	// 成功結束代表 CLI 已讀到第一則 prompt；沒看到 replay 也不再重送。
	held := requeueUnconfirmedTaskReport(t.h.database, t.h.sessionID, t.userMsgID, t.reportStamps, t.promptConfirmed || t.succeeded)
	if t.requeueUnreadSteerReports() {
		held = true
	}
	if !held {
		return
	}
	holdTaskReports(t.h.database, t.h.sessionID)
}

func (t *runTurn) requeueUnreadSteerReports() bool {
	if t.h == nil || t.h.database == nil {
		return false
	}
	rows, err := t.h.database.ListMessageReportStamps(t.h.sessionID)
	if err != nil {
		slog.Info("[task] 讀取未確認插話回報失敗", "session", t.h.sessionID, "err", err)
		return false
	}
	held := false
	for _, row := range rows {
		if row.ID == t.userMsgID {
			if t.promptConfirmed || t.succeeded {
				_ = t.h.database.ClearMessageReportStamps(t.h.sessionID, row.ID)
			}
			continue
		}
		if err := t.h.database.UnmarkTaskReports(row.Stamps); err != nil {
			slog.Error("[task] 未讀到的插話回報改回未送失敗", "session", t.h.sessionID, "err", err)
			continue
		}
		_ = t.h.database.ClearMessageReportStamps(t.h.sessionID, row.ID)
		held = true
		slog.Info("[task] CLI 沒有確認讀到插話回報，已改回未回報", "session", t.h.sessionID, "msg", row.ID)
	}
	return held
}

func requeueUnconfirmedTaskReport(database *db.DB, sessionID string, userMsgID int64, stamps []db.TaskReportStamp, confirmed bool) bool {
	if !unmarkUnconfirmedTaskReport(database, sessionID, userMsgID, stamps, confirmed) {
		return false
	}
	holdTaskReports(database, sessionID)
	return true
}

// holdTaskReports 擋住自動重送，並暫停佇列讓畫面出現「繼續」。
// 失敗時 PauseQueueIfPending 在空佇列不會暫停，只靠 hold 畫面會什麼都沒有。
func holdTaskReports(database *db.DB, sessionID string) {
	if database == nil || sessionID == "" {
		return
	}
	if err := database.HoldTaskReports(sessionID); err != nil {
		slog.Info("[task] 暫停自動重送失敗", "session", sessionID, "err", err)
		return
	}
	if err := database.SetQueuePaused(sessionID, true); err != nil {
		slog.Info("[task] 暫停佇列失敗", "session", sessionID, "err", err)
	}
	BroadcastQueue(database, sessionID)
}

func unmarkUnconfirmedTaskReport(database *db.DB, sessionID string, userMsgID int64, stamps []db.TaskReportStamp, confirmed bool) bool {
	if database == nil || len(stamps) == 0 || confirmed {
		return false
	}
	if err := database.UnmarkTaskReports(stamps); err != nil {
		slog.Error("[task] 未確認的回報改回未送失敗", "session", sessionID, "err", err)
		return false
	}
	if err := database.ClearMessageReportStamps(sessionID, userMsgID); err != nil {
		slog.Info("[task] 清除進行中回報失敗", "session", sessionID, "err", err)
	}
	if err := database.ClearTaskReportInflight(sessionID); err != nil {
		slog.Info("[task] 清除進行中回報失敗", "session", sessionID, "err", err)
	}
	slog.Info("[task] CLI 沒有確認讀到任務回報，已改回未回報並等待下次再送", "session", sessionID, "n", len(stamps))
	return true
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
