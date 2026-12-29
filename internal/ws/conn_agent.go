// wsConn 啟動 agent 任務：runAgent、輸入處理與額度自動繼續。

package ws

import (
	"context"
	"encoding/json"
	"fmt"

	"strings"
	"time"

	"log/slog"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/antigravity"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/claude"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/codex"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/cursor"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/kiro"
	_ "github.com/jerry12122/Claude-Code-Mini-App/internal/kiroacp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
)

// failToStart：建不出 runner 時，本輪直接以失敗收尾並暫停佇列。
func (t *runTurn) failToStart(err error) {
	h := t.h
	slog.Info(fmt.Sprintf("[ws] NewRunner %s: %v", h.agentType, err))
	notice := failureNotice(err.Error())
	if appendErr := h.database.AppendMessageContent(t.msgID, notice); appendErr == nil {
		h.broadcast(serverMsg{Type: "delta", Content: notice})
	}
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
	t.requeueUnconfirmedTaskReport()
	h.pauseQueue()
	noteTaskSessionIdle(h.database, h.sessionID, err.Error())
	notifyTaskAsync(h.botToken, h.tgUserID, h.notifyConfig(), tg.TaskAlert{
		SessionName: h.sess.Name,
		AgentType:   h.agentType,
		Outcome:     tg.OutcomeError,
		Prompt:      notifyTaskPrompt(h.database, h.sessionID, t.userMsgID, t.userPrompt),
		Error:       err.Error(),
	})
}

// runAgent：與 WS 解耦，任務在背景執行。
// allowedOnce：僅「允許此操作」該次 retry 帶入 --allowedTools，不可寫入 DB（否則變成永久 allowlist）。
// userMsgID：本次 prompt 對應的本機 user 訊息 ID（0 表示非使用者輸入，例如重試提示）；Telegram 發送據此綁定本機列。
func (h *wsConn) runAgent(prompt string, allowedOnce []string, userMsgID int64, tgFiles []string, interrupted ...bool) {
	h.runAgentAs("", prompt, allowedOnce, userMsgID, tgFiles, interrupted...)
}

// runAgentAs：modeOnce 非空時只覆蓋這一回合的權限模式，不寫回會話。
func (h *wsConn) runAgentAs(modeOnce, prompt string, allowedOnce []string, userMsgID int64, tgFiles []string, interrupted ...bool) {
	// 閘門必須在第一個 cancel 與任何寫入之前：維護中直接拒絕，不取消、不寫 running、不取出佇列。
	release, err := admitWork()
	if err != nil {
		h.send(updateInProgressMsg(""))
		unmarkUnconfirmedTaskReport(h.database, h.sessionID, userMsgID, loadTaskReportStamps(h.database, h.sessionID, userMsgID), false)
		return
	}
	defer release()
	s, err := h.database.GetSession(h.sessionID)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] GetSession: %v", err))
		h.broadcast(serverMsg{Type: "error", Content: err.Error()})
		requeueUnconfirmedTaskReport(h.database, h.sessionID, userMsgID, loadTaskReportStamps(h.database, h.sessionID, userMsgID), false)
		return
	}
	questions := isCodexQuestionsMode(s)
	if codexCleanupBlocked(s) {
		h.send(serverMsg{Type: "error", Code: codexCleanupCode, Content: codexCleanupMessage})
		requeueUnconfirmedTaskReport(h.database, h.sessionID, userMsgID, loadTaskReportStamps(h.database, h.sessionID, userMsgID), false)
		return
	}
	if questions && !h.canUseCodexQuestions() {
		h.send(serverMsg{Type: "error", Code: "unsupported", Content: errCodexQuestionsUnsupported.Error()})
		requeueUnconfirmedTaskReport(h.database, h.sessionID, userMsgID, loadTaskReportStamps(h.database, h.sessionID, userMsgID), false)
		return
	}
	shellTaskCancel(h.sessionID)
	clearShellPending(h.database, h.sessionID)
	clearInMemoryShellApproval(h.sessionID)
	taskCancel(h.sessionID)
	if err := h.database.FinalizePendingMessagesForSession(h.sessionID); err != nil {
		slog.Info(fmt.Sprintf("[ws] FinalizePendingMessagesForSession: %v", err))
	}
	runnerPrompt, firstInstruction, ok := h.composeRunnerPrompt(s, prompt, userMsgID, len(interrupted) > 0 && interrupted[0])
	if !ok {
		requeueUnconfirmedTaskReport(h.database, h.sessionID, userMsgID, loadTaskReportStamps(h.database, h.sessionID, userMsgID), false)
		return
	}
	h.mu.Lock()
	pm := s.PermissionMode
	if modeOnce != "" {
		pm = modeOnce
	}
	agSid := s.AgentSessionID
	wdir := s.WorkDir
	var cliExtra []string
	if len(s.CliExtraArgs) > 0 {
		cliExtra = append([]string(nil), s.CliExtraArgs...)
	}
	h.mu.Unlock()

	msgID, err := h.database.CreatePendingMessage(h.sessionID)
	if err != nil {
		slog.Info(fmt.Sprintf("[ws] CreatePendingMessage: %v", err))
		h.broadcast(serverMsg{Type: "error", Content: err.Error()})
		requeueUnconfirmedTaskReport(h.database, h.sessionID, userMsgID, loadTaskReportStamps(h.database, h.sessionID, userMsgID), false)
		return
	}
	if err := h.database.BindRoomJob(h.sessionID, userMsgID, msgID); err != nil {
		slog.Error("[room] bind job", "err", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := taskStartWithDone(h.sessionID, cancel, msgID)

	if err := h.database.UpdateSessionStatus(h.sessionID, db.SessionStatusRunning); err != nil {
		slog.Info(fmt.Sprintf("[ws] UpdateSessionStatus running: %v", err))
	}
	h.broadcast(serverMsg{Type: "status", Value: StateThinking})
	noteTaskSessionAttention(h.database, h.sessionID)

	extra := h.runExtraArgs(s, pm, cliExtra, allowedOnce, userMsgID, tgFiles)
	opts := agent.RunOptions{
		Prompt:            runnerPrompt,
		SystemInstruction: nativeSystemInstruction(s),
		SessionID:         agSid,
		WorkDir:           wdir,
		ExtraArgs:         extra,
		CliExtraArgs:      cliExtra,
		OnStart:           func(pid int) { taskSetPid(h.sessionID, msgID, pid) },
	}
	account, accountErr := ResolveAccount(h.agentType, s.AgentProfile)
	opts.Account = account
	if h.replyOptionsEnabled(s) {
		opts.Prompt, opts.SystemInstruction = withReplyOptionsRule(h.agentType, questions, cliExtra, opts.Prompt, opts.SystemInstruction)
	}
	if questions {
		extra[agent.ArgCodexMode] = db.CodexModeQuestions
		opts.RequestQuestion = h.nativeQuestionRequester(ctx)
	}
	// ACP 互動式授權：所有 Antigravity 會話與 kiroacp 共用既有決策流程。
	if h.agentType == agent.TypeKiroACP || h.agentType == agent.TypeAntigravity {
		opts.RequestPermission = h.requestACPPermission
	}
	if h.agentType == agent.TypeAntigravity && strings.TrimSpace(agSid) != "" {
		extra["agy_resume_excerpt"] = acpResumeExcerpt(h.database, h.sessionID, userMsgID)
	}

	t := &runTurn{
		h: h, s: s, ctx: ctx, cancel: cancel, done: done, opts: opts,
		msgID: msgID, userMsgID: userMsgID, userPrompt: prompt, allowedOnce: allowedOnce,
		questions: questions, firstInstruction: firstInstruction,
		observed: -1, permCleanup: func() {},
	}
	if o, held, seen, snapErr := h.database.SnapshotQuotaResume(h.sessionID); snapErr != nil {
		slog.Info(fmt.Sprintf("[ws] quota resume snapshot: %v", snapErr))
	} else {
		t.owned, t.generation, t.observed = o, held, seen
	}
	t.reportStamps = loadTaskReportStamps(h.database, h.sessionID, userMsgID)
	if accountErr != nil {
		t.failToStart(accountErr)
		return
	}
	runner, err := agent.NewRunner(h.agentType)
	if err != nil {
		t.failToStart(err)
		return
	}
	t.runner = runner
	// 跳過授權的單回合不收插話：訪客或任務回報不得混進不審查的回合，改排隊等下一輪。
	if modeOnce == "" && agent.SupportsSteer(runner) {
		ch := make(chan agent.SteerRequest, 8)
		t.opts.Steer = ch
		t.steerBox = &steerInbox{ch: ch, turn: t, done: make(chan struct{})}
		t.opts.OnSteerClosed = t.markSteerClosed
		registerSteerInbox(h.sessionID, t.steerBox)
	}
	slog.Info(fmt.Sprintf("[ws] start %s.Run agentSessionID=%q mode=%s msgID=%d", runner.Name(), opts.SessionID, pm, msgID))
	h.resumeLaunched = true

	// All Claude modes use the prompt bridge for both permissions and AskUserQuestion.
	if h.isClaude {
		t.opts.OnToolUse = func(tool string, input json.RawMessage) { sessionLedger(h.sessionID).Note(wdir, tool, input) }
		gate := h.newRiskGate(pm, modeOnce == "bypassPermissions", account, wdir)
		if a, audit, cleanup, ok := h.setupClaudePermBridge(ctx, gate, extra); ok {
			t.permAsker, t.askAudit, t.permCleanup = a, audit, cleanup
		}
	}

	// goroutine 接手自己的 token；它必須是第一個 defer，確保 taskEnd／drain 之後才放行。
	go t.execute(holdWork())
}

// composeRunnerPrompt 依全域指令、工作室 PM 規則與「立即執行」標記組出送給 CLI 的 prompt。
// ok=false 表示已向前端回報錯誤，呼叫端應直接結束。
func (h *wsConn) composeRunnerPrompt(s *db.Session, prompt string, userMsgID int64, interrupted bool) (runnerPrompt string, firstInstruction, ok bool) {
	runnerPrompt = prompt
	if g := s.GlobalInstruction; userMsgID > 0 && g.Text != "" {
		if g.Mode == db.GlobalInstructionFirst {
			sent, err := h.database.GlobalInstructionSent(h.sessionID)
			if err != nil {
				slog.Error("[ws] read global instruction delivery", "err", err)
				h.broadcast(serverMsg{Type: "error", Content: "無法確認首則全域指令是否已送出"})
				return "", false, false
			}
			firstInstruction = !sent
		}
		if firstInstruction || g.Mode == db.GlobalInstructionEvery {
			runnerPrompt = "全域指令\n" + g.Text + "\n\n使用者訊息\n" + prompt
		}
	}
	if s.LaunchHandoff && userMsgID > 0 && strings.TrimSpace(s.AgentSessionID) == "" {
		runnerPrompt = launchExcerpt(h.database, h.sessionID, userMsgID) + runnerPrompt
	}
	runnerPrompt = withPMCore(h.database, h.sessionID, userMsgID, runnerPrompt)
	if interrupted {
		runnerPrompt = runNowNotice + "\n" + runnerPrompt
	}
	return runnerPrompt, firstInstruction, true
}

// runExtraArgs 組出這一輪交給 runner 的共用旗標（agent.RunOptions.ExtraArgs）。
func (h *wsConn) runExtraArgs(s *db.Session, pm string, cliExtra, allowedOnce []string, userMsgID int64, tgFiles []string) map[string]string {
	extra := map[string]string{
		"miniapp_session_id": h.sessionID,
	}
	if pm != "" {
		extra[agent.ArgPermissionMode] = pm
	}
	if h.isClaude && len(allowedOnce) > 0 {
		extra[agent.ArgAllowedTools] = strings.Join(allowedOnce, ",")
	}
	if h.agentType == agent.TypeCursor && pm == "bypassPermissions" {
		extra[agent.ArgForce] = "true"
	}
	if m := model.ParseModelFromCliArgs(cliExtra); m != "" {
		extra[agent.ArgModel] = m
	}
	if s.Model != "" {
		extra[agent.ArgModel] = s.Model
	}
	if s.Effort != "" && h.agentType != agent.TypeCursor {
		extra[agent.ArgEffort] = s.Effort
	}
	if h.agentType == agent.TypeTelegram && userMsgID > 0 {
		extra["tg_local_message_id"] = fmt.Sprint(userMsgID)
	}
	if h.agentType == agent.TypeTelegram && len(tgFiles) > 0 {
		extra["tg_attachment_ids"] = strings.Join(tgFiles, ",")
	}
	return extra
}

func (h *wsConn) startInput(input clientMsg, queued *db.QueuedMessage) error {
	if queued != nil && queued.BatchID != "" {
		return h.startQueuedBatch(queued)
	}
	s, err := h.database.GetSession(h.sessionID)
	if err != nil {
		return err
	}
	if isCodexQuestionsMode(s) && (!h.canUseCodexQuestions() || (queued != nil && !ownerPlanQueueItem(*queued))) {
		return errCodexQuestionsUnsupported
	}
	prompt, err := attachmentPrompt(h.database, h.sessionID, input.Data, input.AttachmentIDs)
	if err != nil {
		return err
	}
	// 排隊訊息保留原送出者（可能是別條連線、別人排的），其餘用本連線身分。
	who := h.author
	if queued != nil {
		who = queued.Author
	}
	// 署名帶進 prompt，工作室的內部識別轉成對應的通訊角色。
	if who != "" {
		prompt = "[" + db.RoomMessageAuthor(who) + "] " + prompt
	}
	if strings.HasPrefix(who, "room-job:") {
		prompt += "\n[工作室完工入口] 本輪最後答覆會依 job_id=" + strings.TrimPrefix(who, "room-job:") + " 自動回報目前 PM。不要另送未標識的完工通知；若仍需 send_message 完工通知，必帶 completion_job_id=" + strings.TrimPrefix(who, "room-job:") + "，由 server 合併到同一份自動回報。一般詢問不帶此欄位，新版交付另派新 job。"
	}
	// Telegram 的對話內容不進 messages 表：待傳氣泡只存在這次連線，重整後改向 Telegram 要最新頁。
	// 佇列裡的項目也只出列，不晉升成歷史列。
	if h.agentType == agent.TypeTelegram {
		content := input.Data
		files := input.AttachmentIDs
		if queued != nil {
			if err := h.database.DeleteQueuedMessage(h.sessionID, queued.ID); err != nil {
				return err
			}
			content = queued.Content
			files = queued.AttachmentIDs
		}
		id := time.Now().UnixNano()
		h.broadcast(serverMsg{
			Type: "user_message", ID: id, Content: content, Author: who,
			CreatedAt:       time.Now().UTC().Format("2006-01-02 15:04:05"),
			ClientMessageID: fmt.Sprint(id), Delivery: "pending",
		})
		if input.RequestID != "" {
			h.send(serverMsg{Type: "input_accepted", RequestID: input.RequestID})
		}
		// 附件走 sendMedia，不把伺服器路徑當成聊天文字。
		caption := content
		if who != "" {
			caption = "[" + who + "] " + caption
		}
		h.runAgent(caption, nil, id, files)
		return nil
	}
	var m *db.Message
	if queued != nil {
		m, err = h.database.PromoteQueuedMessage(h.sessionID, *queued)
	} else if input.SourceSessionID != "" {
		m, err = h.database.AddUserMessageFromSession(h.sessionID, input.Data, who, input.SourceSessionID, input.AttachmentIDs)
	} else {
		m, err = h.database.AddUserMessageWithAttachments(h.sessionID, input.Data, who, input.AttachmentIDs)
	}
	if err != nil {
		return err
	}
	if !db.IsTaskReportAuthor(m.Author) {
		h.broadcast(serverMsg{Type: "user_message", ID: m.ID, Content: m.Content, CreatedAt: m.CreatedAt, Attachments: m.Attachments, Author: m.Author})
	}
	if input.RequestID != "" {
		h.send(serverMsg{Type: "input_accepted", RequestID: input.RequestID})
	}
	h.runAgent(prompt, nil, m.ID, nil, input.interrupted)
	return nil
}

func (h *wsConn) resumeForQuota() bool {
	h.resumeLaunched = false
	h.dispatcher.ResumeAutomatic()
	return h.resumeLaunched
}
