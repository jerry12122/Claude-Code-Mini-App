package ws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

var errCodexQuestionsUnsupported = db.ErrCodexQuestionsSource

func isCodexQuestionsMode(s *db.Session) bool {
	return s != nil && s.AgentType == agent.TypeCodex && s.CodexMode == db.CodexModeQuestions
}

func ownerPlanQueueItem(q db.QueuedMessage) bool {
	return q.Author == "" && q.SourceSessionID == ""
}

func codexDispatchErrorCode(err error) string {
	if errors.Is(err, agent.ErrProcessCleanupUnconfirmed) {
		return codexCleanupCode
	}
	if errors.Is(err, errCodexModeBusy) {
		return "busy"
	}
	if errors.Is(err, errCodexQuestionsUnsupported) {
		return "unsupported"
	}
	return ""
}

func idleDeliveryError(err error) string {
	if errors.Is(err, agent.ErrProcessCleanupUnconfirmed) {
		return codexCleanupMessage
	}
	if errors.Is(err, db.ErrQueueBatchInvalid) {
		return "連續可一起送的訊息超過 100 筆或 16 MiB，已暫停且未送出"
	}
	return err.Error()
}

const runNowNotice = "上一輪回覆已被使用者中途打斷，以下為新指示。"

func supportsRunNow(agentType string) bool {
	switch agentType {
	// antigravity 兩條路徑（stream-json、ACP）都以 KillTree 收掉子進程樹，ACP 另先送 session/cancel；
	// 與停止按鈕同一套取消流程，之後以 --conversation／session/load 續跑。
	case "claude", "codex", "cursor", "antigravity":
		return true
	default:
		return false
	}
}

// entry 已移除仍須保留舊回合的通知，避免等待逾時後普通送出或重試重疊 resume。
var runNowFinishing sync.Map // sessionID → <-chan struct{}

func runNowPending(sessionID string) <-chan struct{} {
	v, ok := runNowFinishing.Load(sessionID)
	if !ok {
		return nil
	}
	done := v.(<-chan struct{})
	select {
	case <-done:
		runNowFinishing.CompareAndDelete(sessionID, done)
		return nil
	default:
		return done
	}
}

// sessionDispatcher owns admission/queue ordering. Transport only supplies replies
// and the existing runner callback; reconnecting does not create another policy.
type sessionDispatcher struct {
	database                 *db.DB
	sessionID, actor, author string
	start                    func(clientMsg, *db.QueuedMessage) error
	reply                    func(serverMsg) bool
	broadcastQueue           func()
	broadcast                func(serverMsg)
	// quotaGuard 非 nil 時，伺服器自動啟動佇列下一則前先呼叫；回傳非空字串＝額度不足的原因，需暫停佇列。
	quotaGuard func() string
	// onQuotaGuardPause 在額度守門暫停佇列後呼叫（提醒用其他帳號開新會話接手）；nil 表示不提醒。
	onQuotaGuardPause func()
	runNowWait        time.Duration
	ownerQuestions    bool
	// onAccepted 在訊息第一次被接受時呼叫一次（重送不再呼叫）。可能持有 dispatchLock，不可阻塞；nil 表示不需要。
	onAccepted func(clientMsg)
}

// replyAccepted 回覆訊息已接受；第一次接受時另外通知 onAccepted。
func (d *sessionDispatcher) replyAccepted(input clientMsg, value string, duplicate bool) {
	d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID, Value: value})
	if !duplicate && d.onAccepted != nil {
		d.onAccepted(input)
	}
}

func (d *sessionDispatcher) busy(s *db.Session) bool {
	return codexCleanupBlocked(s) || modeExitPending(d.sessionID) || queueBatchBlocked(s, d.sessionID) || runNowPending(d.sessionID) != nil || taskIsActive(d.sessionID) || shellTaskActive(d.sessionID) || strings.TrimSpace(s.PendingDenials) != ""
}

func (d *sessionDispatcher) runNowItem(id int64) (*db.QueuedMessage, error) {
	if modeExitPending(d.sessionID) {
		return nil, errCodexModeBusy
	}
	s, err := d.database.GetSession(d.sessionID)
	if err != nil {
		return nil, err
	}
	if codexCleanupBlocked(s) {
		return nil, agent.ErrProcessCleanupUnconfirmed
	}
	if !supportsRunNow(s.AgentType) {
		return nil, fmt.Errorf("此 agent 不支援立刻執行")
	}
	questions := isCodexQuestionsMode(s)
	if questions && !d.ownerQuestions {
		return nil, errCodexQuestionsUnsupported
	}
	_, permission := permPending(d.sessionID)
	if permission || (!questions && questionPending(d.sessionID) != nil) || strings.TrimSpace(s.PendingDenials) != "" {
		return nil, fmt.Errorf("請先處理待確認的授權或問題")
	}
	if shellTaskActive(d.sessionID) || peekShellPending(d.sessionID) != nil || strings.TrimSpace(s.ShellPending) != "" {
		return nil, fmt.Errorf("請先處理 Shell 任務或待確認指令")
	}
	items, err := d.database.ListQueuedMessages(d.sessionID)
	if err != nil {
		return nil, err
	}
	for _, q := range items {
		if q.ID == id {
			if questions && !ownerPlanQueueItem(q) {
				return nil, errCodexQuestionsUnsupported
			}
			if q.BatchID != "" {
				return nil, db.ErrQueueBatchConflict
			}
			if _, err := attachmentPrompt(d.database, d.sessionID, q.Content, q.AttachmentIDs); err != nil {
				return nil, err
			}
			return &q, nil
		}
	}
	return nil, fmt.Errorf("排隊訊息不存在")
}

func (d *sessionDispatcher) RunNow(id int64) {
	release, err := admitWork()
	if err != nil {
		d.reply(updateInProgressMsg(""))
		return
	}
	defer release()
	dl := dispatchLock(d.sessionID)
	dl.Lock()
	defer dl.Unlock()
	q, err := d.runNowItem(id)
	if err != nil {
		d.reply(serverMsg{Type: "error", Code: codexDispatchErrorCode(err), Content: idleDeliveryError(err)})
		return
	}
	done := runNowPending(d.sessionID)
	if done == nil {
		if oldDone, ok := taskInterruptForRunNow(d.sessionID); ok {
			done = oldDone
			runNowFinishing.Store(d.sessionID, done)
			go func(done <-chan struct{}) {
				<-done
				runNowFinishing.CompareAndDelete(d.sessionID, done)
			}(done)
		}
	}
	if done != nil {
		wait := d.runNowWait
		if wait <= 0 {
			wait = 15 * time.Second
		}
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			select {
			case <-done:
			default:
				d.reply(serverMsg{Type: "error", Content: "等待逾時，舊回合仍在收尾；訊息保留在佇列，請稍後重試"})
				return
			}
		}
	}
	if _, err := d.runNowItem(id); err != nil {
		d.reply(serverMsg{Type: "error", Code: codexDispatchErrorCode(err), Content: idleDeliveryError(err)})
		return
	}
	if taskIsActive(d.sessionID) {
		d.reply(serverMsg{Type: "error", Content: "已有另一個回合啟動，請稍後重試"})
		return
	}
	if err := d.start(clientMsg{Data: q.Content, AttachmentIDs: q.AttachmentIDs, interrupted: done != nil}, q); err != nil {
		d.reply(serverMsg{Type: "error", Code: codexDispatchErrorCode(err), Content: idleDeliveryError(err)})
	}
	d.broadcastQueue()
}

// drainLocked requires the session dispatch lock. Failed preparation leaves the
// queued item untouched and paused, preserving the existing attachment guarantee.
// guarded 只在伺服器自動啟動（任務收尾、重連、授權解除）時為 true；使用者直接送出與按「繼續」不受額度守門影響。
func (d *sessionDispatcher) drainLocked(guarded bool) {
	if paused, err := d.database.QueuePaused(d.sessionID); err != nil || paused {
		return
	}
	if taskSessionQueued(d.database, d.sessionID) {
		return
	}
	items, err := d.database.ListQueuedMessages(d.sessionID)
	if err != nil {
		slog.Info("[ws] ListQueuedMessages", "err", err)
		return
	}
	if len(items) == 0 {
		return
	}
	session, sessionErr := d.database.GetSession(d.sessionID)
	if sessionErr != nil || codexCleanupBlocked(session) {
		return
	}
	if isCodexQuestionsMode(session) && (!d.ownerQuestions || !ownerPlanQueueItem(items[0])) {
		d.reply(serverMsg{Type: "error", Code: "unsupported", Content: errCodexQuestionsUnsupported.Error()})
		return
	}
	if guarded && d.quotaGuard != nil {
		if reason := d.quotaGuard(); reason != "" {
			_ = d.database.SetQueuePaused(d.sessionID, true)
			_ = d.database.SetSessionLastError(d.sessionID, reason)
			d.broadcast(serverMsg{Type: "error", Content: reason})
			if d.onQuotaGuardPause != nil {
				d.onQuotaGuardPause()
			}
			return
		}
	}
	var q db.QueuedMessage
	if queueBatchSupported(session) {
		q, err = d.database.ApplyIdleDelivery(context.Background(), d.sessionID)
		if err != nil {
			_ = d.database.SetQueuePaused(d.sessionID, true)
			_ = d.database.SetSessionLastError(d.sessionID, err.Error())
			d.broadcast(serverMsg{Type: "error", Content: idleDeliveryError(err)})
			return
		}
		if q.ID == 0 {
			return
		}
	} else {
		q = items[0]
	}
	if err := d.start(clientMsg{Data: q.Content, AttachmentIDs: q.AttachmentIDs}, &q); err != nil {
		_ = d.database.SetQueuePaused(d.sessionID, true)
		d.broadcast(serverMsg{Type: "error", Code: codexDispatchErrorCode(err), Content: idleDeliveryError(err)})
	}
	d.broadcastQueue()
}

func (d *sessionDispatcher) Dispatch(input clientMsg) {
	reject := func(err error) {
		kind := "error"
		if input.RequestID != "" {
			kind = "input_rejected"
		}
		d.reply(serverMsg{Type: kind, RequestID: input.RequestID, Code: codexDispatchErrorCode(err), Content: idleDeliveryError(err)})
	}
	uncertain := func(err error) {
		if errors.Is(err, db.ErrInputConflict) {
			reject(err)
			return
		}
		slog.Error("[ws] input acceptance unavailable", "session", d.sessionID, "err", err)
		d.reply(serverMsg{Type: "input_rejected", RequestID: input.RequestID, Code: "retry_input", Content: "暫時無法確認訊息，請稍後使用原訊息重試"})
	}
	if len(input.RequestID) > 128 {
		reject(fmt.Errorf("訊息 ID 不可超過 128 bytes"))
		return
	}
	if strings.TrimSpace(input.Data) == "" && len(input.AttachmentIDs) == 0 {
		reject(fmt.Errorf("請輸入訊息或加入附件"))
		return
	}
	releaseTaskReportHold(d.database, d.sessionID)
	release, err := admitWork()
	if err != nil {
		d.reply(updateInProgressMsg(input.RequestID))
		return
	}
	defer release()
	dl := dispatchLock(d.sessionID)
	dl.Lock()
	defer dl.Unlock()
	if modeExitPending(d.sessionID) {
		reject(errCodexModeBusy)
		return
	}
	s, err := d.database.GetSession(d.sessionID)
	if err != nil {
		reject(err)
		return
	}
	if codexCleanupBlocked(s) {
		reject(agent.ErrProcessCleanupUnconfirmed)
		return
	}
	if isCodexQuestionsMode(s) && (!d.ownerQuestions || input.SourceSessionID != "" || input.agentMessage != nil) {
		reject(errCodexQuestionsUnsupported)
		return
	}
	if input.RequestID != "" {
		accepted, err := d.database.InputAccepted(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs)
		if err != nil {
			uncertain(err)
			return
		}
		if accepted {
			d.reply(serverMsg{Type: "input_accepted", RequestID: input.RequestID})
			if !d.busy(s) && strings.TrimSpace(s.ShellPending) == "" {
				d.drainLocked(false)
			}
			return
		}
	}
	if _, err := attachmentPrompt(d.database, d.sessionID, input.Data, input.AttachmentIDs); err != nil {
		reject(err)
		return
	}
	if strings.TrimSpace(s.ShellPending) != "" {
		reject(fmt.Errorf("請先處理待確認的 Shell 指令"))
		return
	}
	if taskSessionQueued(d.database, d.sessionID) {
		reject(fmt.Errorf("主題還在排隊，開始後才能送出訊息"))
		return
	}
	if input.RequestID != "" {
		// 新接受與取消舊排程同一筆交易。失敗時不留 receipt／佇列，也不啟動。
		// 同一個 request_id 重送不會再次取消。
		duplicate, err := d.database.AcceptInputCancelQuota(d.sessionID, d.actor, input.RequestID, input.Data, d.author, input.AttachmentIDs)
		if err != nil {
			uncertain(err)
			return
		}
		d.replyAccepted(input, "", duplicate)
		d.broadcastQueue()
		if !d.busy(s) {
			d.drainLocked(false)
		}
		return
	}
	// 舊客戶端沒有 request_id：先把新訊息與取消一起提交，再啟動。
	// 不能先 start 再取消，否則新 run 可能已經武裝，晚到的取消會清掉新排程。
	if _, err := d.database.EnqueueAgentMessageCancelQuota(d.sessionID, input.Data, d.author, input.SourceSessionID, input.agentMessage, input.AttachmentIDs...); err != nil {
		reject(err)
		return
	}
	d.broadcastQueue()
	if !d.busy(s) {
		d.drainLocked(false)
	}
}

// Drain 是伺服器自動啟動佇列的入口，會過額度守門。
func (d *sessionDispatcher) Drain() { d.drain(true) }

func (d *sessionDispatcher) drain(guarded bool) error {
	release, err := admitWork()
	if err != nil {
		return err
	}
	defer release()
	dl := dispatchLock(d.sessionID)
	dl.Lock()
	defer dl.Unlock()
	s, err := d.database.GetSession(d.sessionID)
	if err != nil {
		return err
	}
	if isCodexQuestionsMode(s) && !d.ownerQuestions {
		return errCodexQuestionsUnsupported
	}
	if !d.busy(s) && strings.TrimSpace(s.ShellPending) == "" {
		d.drainLocked(guarded)
	}
	d.broadcastQueue()
	return nil
}

// Resume 是使用者按「繼續」。先清掉自動排程，再沿原本的手動恢復啟動一次，不過額度守門。
func (d *sessionDispatcher) Resume() {
	d.resume(true)
}

// ResumeAutomatic 是內部 quota_resume 搶到這一個世代之後的啟動。不清排程，也不把次數歸零。
func (d *sessionDispatcher) ResumeAutomatic() {
	d.resume(false)
}

func (d *sessionDispatcher) resume(cancelSchedule bool) {
	release, err := admitWork()
	if err != nil {
		d.reply(updateInProgressMsg(""))
		return
	}
	defer release()
	dl := dispatchLock(d.sessionID)
	dl.Lock()
	defer dl.Unlock()
	if modeExitPending(d.sessionID) {
		d.reply(serverMsg{Type: "error", Code: "busy", Content: errCodexModeBusy.Error()})
		return
	}
	s, err := d.database.GetSession(d.sessionID)
	if err != nil {
		return
	}
	if codexCleanupBlocked(s) {
		d.reply(serverMsg{Type: "error", Code: codexCleanupCode, Content: codexCleanupMessage})
		return
	}
	if isCodexQuestionsMode(s) && (!d.ownerQuestions || !cancelSchedule) {
		d.reply(serverMsg{Type: "error", Code: "unsupported", Content: errCodexQuestionsUnsupported.Error()})
		return
	}
	if cancelSchedule {
		if err := d.database.CancelQuotaResume(d.sessionID); err != nil {
			d.reply(serverMsg{Type: "error", Content: "無法取消自動繼續，請稍後再試"})
			return
		}
	}
	if err := d.database.SetQueuePaused(d.sessionID, false); err != nil {
		d.reply(serverMsg{Type: "error", Content: "無法恢復佇列，請稍後再試"})
		return
	}
	releaseTaskReportHold(d.database, d.sessionID)
	if !d.busy(s) {
		d.drainLocked(false)
	} // 使用者明確按「繼續」，不再被額度守門擋回
	d.broadcastQueue()
}
