// runTurn：一輪 agent 執行的狀態與背景流程。runAgent 準備好 runner 後交給 execute 在 goroutine 跑完。

package ws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// runTurn 持有一輪執行的參數與收尾旗標。旗標由 runner 回呼與執行 goroutine 依序寫入，
// 與拆分前的閉包變數同一套存取方式，不另加鎖。
type runTurn struct {
	h      *wsConn
	s      *db.Session
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	runner agent.Runner
	opts   agent.RunOptions

	msgID       int64
	userMsgID   int64
	userPrompt  string
	allowedOnce []string
	questions   bool
	// firstInstruction：本輪帶了「首則全域指令」，等模型開始回應才記為已送出。
	firstInstruction bool

	owned      bool
	generation int64
	observed   int64

	permAsker   *claudeAsker
	askAudit    *claudeAskAudit
	permCleanup func()

	content            *messageBuffer
	streamed           atomic.Bool
	permDenied         bool
	runFailed          bool
	succeeded          bool
	errText            string
	cancelled          bool
	interjected        bool
	cleanupUnconfirmed bool

	// result 後程序可能仍活著（例如等 ScheduleWakeup 喚醒），此時後端仍視為忙碌、新訊息會排隊，
	// 但 status 已是 IDLE（MCP 的 ask_session 靠它判斷回合結束，不能改）。另發 lingering 讓前端顯示中斷鈕。
	lingerMu sync.Mutex
	runEnded bool

	steerMu  sync.Mutex
	steerBox *steerInbox

	promptConfirmed bool
	reportStamps    []db.TaskReportStamp
}

// failToStart：建不出 runner 時，本輪直接以失敗收尾並暫停佇列。
func (t *runTurn) failToStart(err error) {
	h := t.h
	slog.Info(fmt.Sprintf("[ws] NewRunner %s: %v", h.agentType, err))
	_ = h.database.FinalizeMessage(t.msgID)
	_ = h.database.FinishRoomJob(h.sessionID, t.msgID, "failed")
	_ = h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusIdle)
	taskEnd(h.sessionID, t.msgID)
	h.broadcast(serverMsg{Type: "error", Content: err.Error()})
	h.broadcast(serverMsg{Type: "status", Value: idleUIStatus(h.database, h.sessionID)})
	recordSessionFailure(h.database, h.sessionID, err.Error())
	if relErr := releaseQuotaResumeRun(h.database, h.sessionID, t.owned, t.generation); relErr != nil {
		slog.Info(fmt.Sprintf("[ws] quota resume release: %v", relErr))
	}
	taskFinish(h.sessionID, t.msgID)
	close(t.done)
	h.pauseQueue()
	t.requeueUnconfirmedTaskReport()
	noteTaskSessionIdle(h.database, h.sessionID, err.Error())
	notifyTaskAsync(h.botToken, h.tgUserID, h.notifyConfig(), tg.TaskAlert{
		SessionName: h.sess.Name,
		AgentType:   h.agentType,
		Outcome:     tg.OutcomeError,
		Prompt:      notifyTaskPrompt(h.database, h.sessionID, t.userMsgID, t.userPrompt),
		Error:       err.Error(),
	})
}

// execute 在背景 goroutine 跑完整輪。defer 的登記順序就是收尾順序的反向，不可調換。
func (t *runTurn) execute(goRelease func()) {
	h := t.h
	defer goRelease()
	defer t.permCleanup()
	defer t.closeSteer()
	// run 結束一定要取消 ctx：卡在授權／提問的請求靠它解除，否則 claude 子進程先結束時項目會永遠殘留。
	defer t.cancel()

	t.content = &messageBuffer{write: func(text string) error { return h.database.AppendMessageContent(t.msgID, text) }, send: h.broadcast}
	defer func() {
		t.steerMu.Lock()
		buf := t.content
		t.steerMu.Unlock()
		if buf != nil {
			_ = buf.Flush()
		}
	}()
	// 晚於授權通道註冊才綁定；尚未綁定時稽核只寫 log，允許行為不丟。
	if t.askAudit != nil {
		t.askAudit.bindSave(t.appendAutoAllow)
	}

	// 最後登記的收尾 defer 先解除舊任務登記，drainIfIdle 才會看到閒置。
	defer t.settleQueue()
	// 本體已定稿並寫回 idle；必須先通知，再進入可能等待 dispatchLock 的佇列決策。
	defer t.finishTask()

	// stream 不含 model，run 前解析並推送。
	if isStreamless(h.agentType) || h.agentType == agent.TypeKiroACP {
		info := resolveStreamless(t.s, h.agentType)
		if p := persistInfoUpdate(h.database, h.sessionID, info); p != nil {
			h.broadcast(serverMsg{Type: "model_update", Model: p})
		}
	}

	t.finish(t.runRunner())
}

// appendNotice：把說明寫進本則回覆（落 DB＋即時廣播）。尚未開始串流時先補 streaming 狀態，
// 前端的 delta 只會接在最後一則訊息上。自動允許的稽核可能從 MCP goroutine 呼叫，所以拿 steerMu。
func (t *runTurn) appendNotice(text string) {
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	t.appendNoticeLocked(text)
}

func (t *runTurn) appendNoticeLocked(text string) {
	if text == "" {
		return
	}
	if t.streamed.CompareAndSwap(false, true) {
		t.h.broadcast(serverMsg{Type: "status", Value: StateStreaming})
	}
	if t.content == nil {
		return
	}
	if err := errors.Join(t.content.Append(text, serverMsg{Type: "delta", Content: text}), t.content.Flush()); err != nil {
		slog.Info(fmt.Sprintf("[ws] AppendMessageContent (notice): %v", err))
	}
}

// settleQueue：收尾決定佇列走向。等授權時不動佇列；成功才續跑；失敗／中斷暫停，避免錯誤連鎖。
func (t *runTurn) settleQueue() {
	h := t.h
	switch {
	case t.interjected || t.cleanupUnconfirmed:
		if err := releaseQuotaResumeRun(h.database, h.sessionID, t.owned, t.generation); err != nil {
			slog.Info(fmt.Sprintf("[ws] quota resume release: %v", err))
		}
	case t.permDenied:
	case t.succeeded && !t.runFailed && !t.cancelled:
		clearSessionFailure(h.database, h.sessionID)
		if err := releaseQuotaResumeRun(h.database, h.sessionID, t.owned, t.generation); err != nil {
			slog.Info(fmt.Sprintf("[ws] quota resume release: %v", err))
		}
		// 這一輪進行中使用者按了密文卡：現在才替他叫醒 agent（會排在已排隊的訊息後面）。
		h.sendDeferredWakes()
		releaseTaskReportHold(h.database, h.sessionID)
		h.drainIfIdle()
	default:
		refreshQuota := h.ho.quotaResumeRefresh
		if refreshQuota == nil && h.quotaSvc != nil {
			key := h.quotaKey()
			refreshQuota = func(ctx context.Context, _ string) (quota.Snapshot, error) {
				return h.quotaSvc.RefreshAfterRun(ctx, key)
			}
		}
		if err := finishHeldQuotaResume(h.database, h.sessionID, h.agentType, t.userMsgID, t.runFailed || !t.succeeded, t.cancelled, t.permDenied, refreshQuota, time.Now(), t.generation, t.observed); err != nil {
			slog.Info(fmt.Sprintf("[ws] quota resume arm: %v", err))
		}
		if err := releaseQuotaResumeRun(h.database, h.sessionID, t.owned, t.generation); err != nil {
			slog.Info(fmt.Sprintf("[ws] quota resume release: %v", err))
		}
		h.pauseQueue()
		if t.cancelled {
			dropDeferredWakes(h.sessionID)
		}
		if (t.runFailed || !t.succeeded) && !t.cancelled && t.userMsgID > 0 {
			go h.offerAccountSwitch(100, notifyTaskPrompt(h.database, h.sessionID, t.userMsgID, t.userPrompt), true)
		}
	}
}

// finishTask：解除任務登記、通知中斷，並關閉 done 讓等待者放行。
func (t *runTurn) finishTask() {
	h := t.h
	t.interjected = taskFinish(h.sessionID, t.msgID)
	if t.cancelled && !t.cleanupUnconfirmed && !t.permDenied && !t.interjected {
		notifyTaskAsync(h.botToken, h.tgUserID, h.notifyConfig(), tg.TaskAlert{
			SessionName: h.sess.Name,
			AgentType:   h.agentType,
			Outcome:     tg.OutcomeCancelled,
			Prompt:      notifyTaskPrompt(h.database, h.sessionID, t.userMsgID, t.userPrompt),
		})
	}
	close(t.done)
}

// runRunner 執行 CLI。Codex questions 模式把 done 留到清理紀錄寫完才套用。
func (t *runTurn) runRunner() error {
	if !t.questions {
		return t.runner.Run(t.ctx, t.opts, t.applyRunEvent)
	}
	var terminal *agent.Event
	err := runWithCodexCleanupRecord(t.h.database, t.h.sessionID, func() error {
		return t.runner.Run(t.ctx, t.opts, func(e agent.Event) {
			if e.Type == agent.EventDone {
				terminal = &e
				return
			}
			t.applyRunEvent(e)
		})
	})
	if err == nil && terminal != nil {
		t.applyRunEvent(*terminal)
	}
	return err
}

// markSteerClosed：runner 已關 stdin，之後的插話改排隊。通道留到 closeSteer 再關。
func (t *runTurn) markSteerClosed() {
	t.steerMu.Lock()
	box := t.steerBox
	t.steerMu.Unlock()
	if box == nil {
		return
	}
	box.markClosed()
	unregisterSteerInbox(t.h.sessionID, box)
}

// closeSteer 結束本輪插話通道。stdin 若還開著，一併標成已關。
func (t *runTurn) closeSteer() {
	t.steerMu.Lock()
	box := t.steerBox
	t.steerBox = nil
	t.steerMu.Unlock()
	if box == nil {
		return
	}
	box.markClosed()
	unregisterSteerInbox(t.h.sessionID, box)
	close(box.ch)
}

// applyRunEvent 套用 runner 送來的一則事件：改狀態、寫庫、廣播。新的回合行為優先放在這條路徑。
func (t *runTurn) applyRunEvent(e agent.Event) {
	t.steerMu.Lock()
	defer t.steerMu.Unlock()
	h := t.h
	if t.firstInstruction && !t.runFailed {
		// A model response confirms receipt. Starting the CLI alone does not.
		switch e.Type {
		case agent.EventDelta, agent.EventThinking, agent.EventToolStarted, agent.EventPermDenied, agent.EventDone:
			if err := h.database.MarkGlobalInstructionSent(h.sessionID, t.userMsgID); err != nil {
				slog.Error("[ws] save global instruction delivery", "err", err)
			} else {
				t.firstInstruction = false
			}
		}
	}
	if e.Type != agent.EventDelta {
		if flushErr := t.content.Flush(); flushErr != nil {
			t.runFailed = true
			t.errText = flushErr.Error()
			t.cancel()
			h.broadcast(serverMsg{Type: "error", Content: t.errText})
			return
		}
	}

	// 中止後仍處理 delta/done/error，避免進程收尾時文字被丟棄成空白訊息。
	if t.ctx.Err() != nil {
		switch e.Type {
		case agent.EventDelta, agent.EventDone, agent.EventError, agent.EventPermDenied, agent.EventSessionInit:
		default:
			return
		}
	}
	switch e.Type {
	case agent.EventPromptReplay:
		t.notePromptConfirmed()

	case agent.EventStreamStart:
		t.streamed.Store(true)
		h.broadcast(serverMsg{Type: "status", Value: StateStreaming})

	case agent.EventThinking:
		t.noteNonClaudePromptProgress()
		// 思考鏈：不寫 DB、不改狀態，直接廣播給前端覆寫顯示。
		if e.Text != "" {
			h.broadcast(serverMsg{Type: "thinking", Content: e.Text})
		}

	case agent.EventActivity:
		if e.Text != "" {
			h.broadcast(serverMsg{Type: "activity", Content: e.Text})
		}

	case agent.EventDelta:
		t.noteNonClaudePromptProgress()
		if e.Text != "" {
			if err := t.content.Append(e.Text, serverMsg{Type: "delta", Content: e.Text}); err != nil {
				slog.Info(fmt.Sprintf("[ws] AppendMessageContent: %v", err))
				t.cancel()
			}
		}

	case agent.EventSessionInit:
		t.onSessionInit(e)

	case agent.EventPermDenied:
		t.onPermDenied(e)

	case agent.EventDone:
		t.noteNonClaudePromptProgress()
		t.onDone(e)

	case agent.EventError:
		if e.Err != nil {
			t.runFailed = true
			t.errText = agent.PreferErrorText(t.errText, e.Err.Error())
			if !t.questions {
				h.broadcast(serverMsg{Type: "error", Content: t.errText})
			}
		}
	}
}

// saveAgentSessionID 記下 CLI 回報的 agent session id，供下一輪 --resume。
func (h *wsConn) saveAgentSessionID(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id != "" && id != h.agentSessionID {
		h.agentSessionID = id
		if err := h.database.UpdateAgentSessionID(h.sessionID, h.agentSessionID); err != nil {
			slog.Info(fmt.Sprintf("[ws] UpdateAgentSessionID: %v", err))
		}
	}
}

func (t *runTurn) onSessionInit(e agent.Event) {
	h := t.h
	if e.SessionID == "" && e.Model == nil {
		return
	}
	h.saveAgentSessionID(e.SessionID)
	if e.Model != nil {
		p := persistModelUpdate(h.database, h.sessionID, e.Model)
		if p.DisplayText != "" && p.DisplayText != "—" {
			h.broadcast(serverMsg{Type: "model_update", Model: &p})
		}
	}
}

func (t *runTurn) onPermDenied(e agent.Event) {
	h := t.h
	if !h.isClaude {
		return
	}
	// 已由使用者在授權面板回答過的（prompt-tool 回 deny 後 result 仍會列出），不再重複詢問。
	denials := t.permAsker.dropAnswered(e.Denials)
	filtered := denials[:0:0]
	for _, d := range denials {
		if d.ToolName == "AskUserQuestion" {
			t.appendNoticeLocked("\n\nClaude 的問題未能透過互動通道送達，請在聊天中補充答案或請它重新提問。\n" + string(d.ToolInput))
		} else {
			filtered = append(filtered, d)
		}
	}
	denials = filtered
	// 被 deny 規則擋下、或「允許」後重跑仍被拒的，按允許也不會過：改成說明原因，不進等授權。
	pending, blocked := splitDenials(denials)
	pending, still := splitStillDenied(t.allowedOnce, pending)
	t.appendNoticeLocked(blockedNotice(blocked))
	t.appendNoticeLocked(stillDeniedNotice(still))
	if len(pending) == 0 {
		return
	}
	t.permDenied = true
	if raw, err := json.Marshal(pending); err == nil {
		if err := h.database.UpdatePendingDenials(h.sessionID, string(raw)); err != nil {
			slog.Info(fmt.Sprintf("[ws] UpdatePendingDenials: %v", err))
		}
	}
	if err := h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusAwaitingConfirm); err != nil {
		slog.Info(fmt.Sprintf("[ws] UpdateSessionStatus awaiting_confirm: %v", err))
	}
	h.broadcast(serverMsg{Type: "status", Value: StateAwaitingConfirm})
	h.broadcast(serverMsg{Type: "permission_request", Tools: pending, RetryTools: true})
	noteTaskSessionAttention(h.database, h.sessionID)
	notifyTaskAsync(h.botToken, h.confirmNotifyID(), h.notifyConfig(), tg.TaskAlert{
		SessionName: h.sess.Name,
		Outcome:     tg.OutcomeConfirm,
	})
}

func (t *runTurn) onDone(e agent.Event) {
	h := t.h
	h.saveAgentSessionID(e.SessionID)

	rt := strings.TrimSpace(e.ResultText)
	if rt != "" {
		if err := h.database.UpdateMessageResultText(t.msgID, rt); err != nil {
			slog.Info(fmt.Sprintf("[ws] UpdateMessageResultText: %v", err))
		}
		if err := h.database.FillMessageContentIfEmpty(t.msgID, rt); err != nil {
			slog.Info(fmt.Sprintf("[ws] FillMessageContentIfEmpty: %v", err))
		}
		h.broadcast(serverMsg{Type: "message_result_text", ID: t.msgID, Content: rt})
	}

	// 中止中收到 result：只救內容，不當成功完成（避免提早「任務完成」）。
	if t.ctx.Err() != nil {
		return
	}
	if t.permDenied || t.runFailed {
		return
	}
	t.succeeded = true
	if h.agentType == agent.TypeTelegram {
		_ = h.database.DeleteEmptyMessage(t.msgID)
	}
	if err := h.database.FinalizeMessage(t.msgID); err != nil {
		slog.Info(fmt.Sprintf("[ws] FinalizeMessage: %v", err))
	}
	clearPendingDenials(h.database, h.sessionID)
	if err := h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusIdle); err != nil {
		slog.Info(fmt.Sprintf("[ws] UpdateSessionStatus idle: %v", err))
	}
	h.broadcast(serverMsg{Type: "status", Value: idleUIStatus(h.database, h.sessionID)})
	// 延遲一下再通知：一般情況程序毫秒內就退出，不需閃一下中斷鈕。
	time.AfterFunc(lingerNoticeDelay, func() {
		t.lingerMu.Lock()
		defer t.lingerMu.Unlock()
		if !t.runEnded {
			h.broadcast(serverMsg{Type: "lingering", Value: "on"})
		}
	})
	notifyTaskAsync(h.botToken, h.tgUserID, h.notifyConfig(), tg.TaskAlert{
		SessionName: h.sess.Name,
		Outcome:     tg.OutcomeSuccess,
	})
	if h.quotaSvc != nil {
		go func(at string) {
			snap, err := h.quotaSvc.RefreshAfterRun(context.Background(), at)
			if err != nil {
				slog.Info(fmt.Sprintf("[quota] refresh after run %s: %v", at, err))
			}
			p := snap.ToPayload()
			h.broadcast(serverMsg{Type: "quota_update", Quota: &p})
		}(h.quotaKey())
	}
}

// finish：runner 結束後收尾，判定成功／失敗／中斷／交接，寫回狀態並通知。
func (t *runTurn) finish(err error) {
	h := t.h
	t.steerMu.Lock()
	buf := t.content
	t.steerMu.Unlock()
	if buf != nil {
		if flushErr := buf.Flush(); flushErr != nil {
			err = errors.Join(err, flushErr)
		}
	}
	t.cleanupUnconfirmed = t.questions && errors.Is(err, agent.ErrProcessCleanupUnconfirmed)
	if t.cleanupUnconfirmed {
		// RunNow 在 done 關閉後重查這個標記；此處先保留佇列與舊 thread。
		markCodexCleanupFailure(h.database, h.sessionID, err)
		h.pauseQueue()
	}
	t.lingerMu.Lock()
	t.runEnded = true
	h.broadcast(serverMsg{Type: "lingering", Value: "off"})
	t.lingerMu.Unlock()

	if errors.Is(t.ctx.Err(), context.Canceled) {
		t.cancelled = true
	}

	handedOff := t.tryHandoff(err)
	t.reportRunError(err, handedOff)

	if (err != nil || t.cancelled || (t.runFailed && err == nil)) && !t.permDenied {
		if h.agentType == agent.TypeTelegram && !t.runFailed {
			_ = h.database.DeleteEmptyMessage(t.msgID)
		}
		if finErr := h.database.FinalizeMessage(t.msgID); finErr != nil {
			slog.Info(fmt.Sprintf("[ws] FinalizeMessage (err/cancel path): %v", finErr))
		}
		if stErr := h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusIdle); stErr != nil {
			slog.Info(fmt.Sprintf("[ws] UpdateSessionStatus idle (err/cancel path): %v", stErr))
		}
		h.broadcast(serverMsg{Type: "status", Value: idleUIStatus(h.database, h.sessionID)})
	}

	if t.permDenied {
		noteTaskSessionAttention(h.database, h.sessionID)
		return
	}
	t.finishRoomJob()
	t.requeueUnconfirmedTaskReport()
	noteTaskSessionIdle(h.database, h.sessionID, t.errText)
}

// tryHandoff：agent session 救不回來時保留本會話，另開新會話讓它透過 MCP 讀本會話後接手。
// 自動交接沒有成功建立新會話時，廣播結構化資訊讓前端提供「建立接手會話」按鈕（不解析錯誤顯示字串）。
func (t *runTurn) tryHandoff(err error) (handedOff bool) {
	h := t.h
	if err == nil || t.cancelled || t.cleanupUnconfirmed || !errors.Is(err, agent.ErrHandoff) {
		return false
	}
	ns, herr := startHandoff(h.database, t.s, t.userPrompt, err)
	if herr != nil {
		slog.Info(fmt.Sprintf("[ws] %s 自動交接失敗，改回報原錯誤: %v", h.agentType, herr))
		info := newManualHandoffInfo(t.s, t.userPrompt, err)
		h.broadcast(serverMsg{Type: "handoff_available", Handoff: &info})
		return false
	}
	slog.Info(fmt.Sprintf("[ws] %s 已自動交接 %s → %s", h.agentType, h.sessionID, ns.ID))
	t.appendNotice(fmt.Sprintf("⚠️ %s 這個會話執行失敗（%v）。已自動建立新會話「%s」接手，它會讀取本會話的對話後繼續處理，請到側欄查看。", h.agentType, strings.TrimPrefix(err.Error(), agent.ErrHandoff.Error()+": "), ns.Name))
	return true
}

// reportRunError 依 runner 的回傳值記 log、決定錯誤文字並廣播。
func (t *runTurn) reportRunError(err error, handedOff bool) {
	h := t.h
	switch {
	case t.cleanupUnconfirmed:
		t.runFailed, t.errText = true, codexCleanupMessage
		h.broadcast(serverMsg{Type: "error", Content: t.errText})
	case err != nil && !handedOff:
		if t.cancelled {
			slog.Info(fmt.Sprintf("[ws] %s.Run cancelled", h.agentType))
			return
		}
		slog.Info(fmt.Sprintf("[ws] %s.Run error: %v", h.agentType, err))
		if !t.runFailed {
			t.runFailed = true
			t.errText = err.Error()
		} else {
			t.errText = agent.PreferErrorText(t.errText, err.Error())
		}
		h.broadcast(serverMsg{Type: "error", Content: t.errText})
	case t.cancelled:
		slog.Info(fmt.Sprintf("[ws] %s.Run cancelled (exit 0)", h.agentType))
	default:
		slog.Info(fmt.Sprintf("[ws] %s.Run finished OK", h.agentType))
	}
}

// finishRoomJob 寫回工作室任務結果，失敗時記錄並推播。
func (t *runTurn) finishRoomJob() {
	h := t.h
	outcome := "done"
	if t.cleanupUnconfirmed {
		outcome = "failed"
	} else if t.cancelled {
		outcome = "interrupted"
	} else if t.runFailed || !t.succeeded {
		outcome = "failed"
	}
	if jobErr := h.database.FinishRoomJob(h.sessionID, t.msgID, outcome); jobErr != nil {
		slog.Error("[room] finish job", "err", jobErr)
	}
	if t.runFailed && (!t.cancelled || t.cleanupUnconfirmed) {
		if !t.cleanupUnconfirmed {
			recordSessionFailure(h.database, h.sessionID, t.errText)
		}
		notifyTaskAsync(h.botToken, h.tgUserID, h.notifyConfig(), tg.TaskAlert{
			SessionName: h.sess.Name,
			AgentType:   h.agentType,
			Outcome:     tg.OutcomeError,
			Prompt:      notifyTaskPrompt(h.database, h.sessionID, t.userMsgID, t.userPrompt),
			Error:       t.errText,
		})
	}
}
