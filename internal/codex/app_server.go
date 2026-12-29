package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/media"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
)

const (
	appServerInterruptGrace = 150 * time.Millisecond
	appServerShutdownGrace  = 2 * time.Second
)

type appServerTurnState struct {
	threadID        string
	turnID          string
	agentMsgs       int
	activeDeltaItem string
	streamedItems   map[string]bool
	terminalSeen    bool
	terminalStatus  string
	lastErrMsg      string
	images          media.TurnImages
	question        *nativePendingQuestion
	questionIDs     map[string]bool
	secrets         []string
	secretOutput    strings.Builder
}

type appServerItemPayload struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Summary   []string        `json:"summary"`
	Content   []string        `json:"content"`
	Command   string          `json:"command"`
	Query     string          `json:"query"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Status    string          `json:"status"`
	ExitCode  *int            `json:"exitCode"`
	Message   string          `json:"message"`
	Changes   []struct {
		Path string `json:"path"`
	} `json:"changes"`
	Items []struct {
		Text      string `json:"text"`
		Completed bool   `json:"completed"`
	} `json:"items"`
	Path      string          `json:"path"`      // imageView
	SavedPath string          `json:"savedPath"` // imageGeneration
	Result    json.RawMessage `json:"result"`    // mcpToolCall 是物件，imageGeneration 是 base64 字串
}

func emitNonCancelError(ctx context.Context, cb agent.EventCallback, err error) error {
	if err != nil && (ctx.Err() == nil || errors.Is(err, agent.ErrProcessCleanupUnconfirmed)) {
		cb(agent.Event{Type: agent.EventError, Err: err})
	}
	return err
}

func newThreadResumeParams(opts agent.RunOptions, model string) threadResumeParams {
	return threadResumeParams{
		ThreadID:       opts.SessionID,
		Model:          model,
		CWD:            opts.WorkDir,
		ApprovalPolicy: "never",
		Sandbox:        "read-only",
		ExcludeTurns:   true,
	}
}

func (r *Runner) runQuestionsAppServer(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) (runErr error) {
	closeSteer := onceCloseCodexSteer(opts)
	defer closeSteer()
	defer func() { emitNonCancelError(ctx, cb, runErr) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	stopReject := startCodexSteerRejector(ctx, opts)
	defer stopReject()
	codexBin, err := ResolveBin()
	if err != nil {
		return err
	}

	client, err := startAppServerClient(codexBin, opts.WorkDir, codexEnv(opts.Account), opts.OnStart)
	if err != nil {
		return err
	}
	aborted := true
	defer func() {
		if aborted {
			if cleanupErr := client.abort(); cleanupErr != nil {
				runErr = errors.Join(runErr, cleanupErr)
			}
		}
	}()

	setupCtx, cancelSetup := context.WithTimeout(ctx, 60*time.Second)
	defer cancelSetup()
	threadID, effectiveModel, err := openQuestionsThread(setupCtx, client, opts)
	if err != nil {
		return err
	}

	st := &appServerTurnState{
		threadID:      threadID,
		streamedItems: make(map[string]bool),
		questionIDs:   make(map[string]bool),
	}
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: threadID, Model: model.AgentSnapshot(model.InfoFromStream(agent.TypeCodex, effectiveModel))})

	turnID, err := startPlanTurn(setupCtx, client, opts, threadID, effectiveModel)
	cancelSetup()
	if err != nil {
		return err
	}
	st.turnID = turnID

	stopReject()
	stopSteer := startCodexSteerPump(ctx, client, threadID, turnID, opts, closeSteer)
	defer stopSteer()

	if err := drivePlanTurnLoop(ctx, client, st, opts.RequestQuestion, cb); err != nil {
		return err
	}

	aborted = false
	if waitErr := client.closeClean(appServerShutdownGrace); waitErr != nil {
		return fmt.Errorf("codex app-server exited with error: %w", waitErr)
	}
	if !st.terminalSeen || st.terminalStatus != "completed" {
		return errors.New("codex app-server: turn did not reach completed status")
	}
	if st.lastErrMsg != "" {
		return errors.New(st.lastErrMsg)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	cb(agent.Event{Type: agent.EventDone})
	return nil
}

func openQuestionsThread(ctx context.Context, client *appServerClient, opts agent.RunOptions) (string, string, error) {
	if err := client.initialize(ctx); err != nil {
		return "", "", err
	}
	reqModel := optionExtraArg(opts.ExtraArgs, agent.ArgModel)
	var res threadSessionResult
	isResume := opts.SessionID != ""
	if isResume {
		params := newThreadResumeParams(opts, reqModel)
		if err := client.call(ctx, appServerMethodThreadResume, params, &res); err != nil {
			return "", "", err
		}
	} else {
		params := threadStartParams{
			Model:                 reqModel,
			CWD:                   opts.WorkDir,
			ApprovalPolicy:        "never",
			Sandbox:               "read-only",
			DeveloperInstructions: opts.SystemInstruction,
		}
		if err := client.call(ctx, appServerMethodThreadStart, params, &res); err != nil {
			return "", "", err
		}
	}
	if err := validateThreadSessionResult(res, opts.SessionID, opts.WorkDir, reqModel, isResume); err != nil {
		return "", "", err
	}
	effectiveModel := reqModel
	if effectiveModel == "" {
		effectiveModel = strings.TrimSpace(res.Model)
	}
	return res.Thread.ID, effectiveModel, nil
}

func startPlanTurn(ctx context.Context, client *appServerClient, opts agent.RunOptions, threadID, model string) (string, error) {
	effort := optionExtraArg(opts.ExtraArgs, agent.ArgEffort)
	params := turnStartParams{
		ThreadID: threadID,
		Input: []turnInputTextItem{
			{Type: "text", Text: opts.Prompt, TextElements: []any{}},
		},
		Model:             model,
		Effort:            effort,
		CollaborationMode: buildCollaborationMode("plan", model, effort),
	}
	var res turnStartResult
	if err := client.call(ctx, appServerMethodTurnStart, params, &res); err != nil {
		return "", err
	}
	if res.Turn.ID == "" {
		return "", errors.New("codex app-server turn/start returned empty turn id")
	}
	return res.Turn.ID, nil
}

func drivePlanTurnLoop(ctx context.Context, client *appServerClient, st *appServerTurnState, ask func(context.Context, []agent.Question) (map[string][]string, error), cb agent.EventCallback) error {
	defer st.clearQuestion()
	defer func() {
		if st.secretOutput.Len() > 0 {
			cb(agent.Event{Type: agent.EventDelta, Text: st.redact(st.secretOutput.String())})
		}
	}()
	emit := func(e agent.Event) { st.emit(cb, e) }
	handle := func(msg rpcMessage) (bool, error) {
		if msg.Method == appServerMethodRequestUserInput {
			return false, st.startQuestion(ctx, client, msg, ask)
		}
		if msg.Method == "serverRequest/resolved" && len(msg.ID) == 0 {
			st.resolveQuestion(msg.Params)
			return false, nil
		}
		return handlePlanMessage(client, msg, st, emit)
	}
	for {
		if err := ctx.Err(); err != nil {
			intCtx, cancel := context.WithTimeout(context.Background(), appServerInterruptGrace)
			defer cancel()
			_ = client.call(intCtx, appServerMethodTurnInterrupt, turnInterruptParams{ThreadID: st.threadID, TurnID: st.turnID}, nil)
			return err
		}
		if st.lastErrMsg == "Codex 問答的回覆超過安全輸出上限" {
			return errors.New(st.lastErrMsg)
		}
		// 先處理已收到的 resolved／terminal，避免晚答回到已失效的原生請求。
		select {
		case msg := <-client.eventsCh:
			if done, err := handle(msg); done || err != nil {
				return err
			}
			continue
		default:
		}
		var answer, questionEnd <-chan struct{}
		if st.question != nil {
			answer = st.question.done
			questionEnd = st.question.ctx.Done()
		}
		select {
		case msg := <-client.eventsCh:
			if done, err := handle(msg); done || err != nil {
				return err
			}
		case <-client.doneCh:
			if len(client.eventsCh) > 0 {
				continue
			}
			if err := client.getReadErr(); err != nil {
				return err
			}
			return errors.New("codex app-server exited before turn/completed")
		case <-answer:
			if len(client.eventsCh) > 0 || ctx.Err() != nil {
				continue
			}
			select {
			case <-client.doneCh:
				return errors.New("Codex 問答程序已結束")
			default:
			}
			if err := st.sendQuestionAnswer(client); err != nil {
				return err
			}
		case <-questionEnd:
			if ctx.Err() == nil {
				return errors.New("Codex 問答等待逾時")
			}
		case <-ctx.Done():
		}
	}
}

func handlePlanMessage(client *appServerClient, msg rpcMessage, st *appServerTurnState, cb agent.EventCallback) (bool, error) {
	if isServerRequest(msg) {
		const text = "codex app-server: unsupported server request"
		_ = client.replyError(msg.ID, appServerErrUnsupportedCode, text)
		return false, errors.New(text)
	}
	switch msg.Method {
	case "item/agentMessage/delta":
		handlePlanAgentDelta(msg.Params, st, cb)
	case "item/started", "item/completed":
		handlePlanItemNotification(msg.Method == "item/completed", msg.Params, st, cb)
	case "error":
		handlePlanErrorNotification(msg.Params, st)
	case "turn/completed":
		return handlePlanTurnCompleted(msg.Params, st)
	}
	return false, nil
}

func handlePlanAgentDelta(raw json.RawMessage, st *appServerTurnState, cb agent.EventCallback) {
	var p struct {
		ThreadID string `json:"threadId"`
		TurnID   string `json:"turnId"`
		ItemID   string `json:"itemId"`
		Delta    string `json:"delta"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return
	}
	if p.ThreadID != st.threadID || (p.TurnID != "" && p.TurnID != st.turnID) || p.Delta == "" {
		return
	}
	text := p.Delta
	if p.ItemID != "" {
		st.streamedItems[p.ItemID] = true
		if st.activeDeltaItem != p.ItemID {
			if st.agentMsgs > 0 {
				text = "\n\n" + text
			}
			st.activeDeltaItem = p.ItemID
			st.agentMsgs++
		}
	}
	cb(agent.Event{Type: agent.EventDelta, Text: text})
}

func handlePlanItemNotification(completed bool, raw json.RawMessage, st *appServerTurnState, cb agent.EventCallback) {
	var p struct {
		ThreadID string                `json:"threadId"`
		TurnID   string                `json:"turnId"`
		Item     *appServerItemPayload `json:"item"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Item == nil {
		return
	}
	if p.ThreadID != st.threadID || (p.TurnID != "" && p.TurnID != st.turnID) {
		return
	}
	item := p.Item
	if item.Type == "reasoning" {
		cb(agent.Event{Type: agent.EventThinking, Text: appServerReasoningText(item)})
	}
	if label := appServerItemActivity(item); label != "" {
		if completed && item.Type != "todoList" && item.Type != "todo_list" {
			prefix := "已完成："
			if item.Status == "failed" || (item.ExitCode != nil && *item.ExitCode != 0) {
				prefix = "執行失敗："
			}
			label = prefix + label
		}
		cb(agent.Event{Type: agent.EventActivity, Text: label})
	}
	if completed {
		if text := appServerItemImages(item, &st.images); text != "" {
			cb(agent.Event{Type: agent.EventDelta, Text: text})
		}
	}
	if !completed || (item.Type != "agentMessage" && item.Type != "agent_message") || item.Text == "" {
		return
	}
	if item.ID != "" && st.streamedItems[item.ID] {
		return
	}
	text := item.Text
	if st.agentMsgs > 0 {
		text = "\n\n" + text
	}
	st.agentMsgs++
	cb(agent.Event{Type: agent.EventDelta, Text: text})
}

func handlePlanErrorNotification(raw json.RawMessage, st *appServerTurnState) {
	var p struct {
		ThreadID  string `json:"threadId"`
		TurnID    string `json:"turnId"`
		WillRetry bool   `json:"willRetry"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.WillRetry {
		return
	}
	if p.ThreadID != st.threadID || (p.TurnID != "" && p.TurnID != st.turnID) {
		return
	}
	if msg := strings.TrimSpace(p.Error.Message); msg != "" {
		st.lastErrMsg = "Codex Plan 回合失敗"
	}
}

func handlePlanTurnCompleted(raw json.RawMessage, st *appServerTurnState) (bool, error) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" || p.Turn.ID == "" || p.Turn.Status == "" {
		return false, errors.New("Codex Plan 回合終止事件格式無效")
	}
	if p.ThreadID != st.threadID || p.Turn.ID != st.turnID {
		return false, nil
	}
	st.terminalSeen = true
	st.terminalStatus = p.Turn.Status
	if p.Turn.Status != "completed" {
		return false, errors.New("Codex Plan 回合未成功完成")
	}
	return true, nil
}

func runSetDefaultCollaborationMode(ctx context.Context, opts agent.RunOptions) (runErr error) {
	if strings.TrimSpace(opts.SessionID) == "" {
		return errors.New("codex: SetDefaultCollaborationMode requires non-empty SessionID")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	codexBin, err := ResolveBin()
	if err != nil {
		return err
	}

	client, err := startAppServerClient(codexBin, opts.WorkDir, codexEnv(opts.Account), opts.OnStart)
	if err != nil {
		return err
	}
	aborted := true
	defer func() {
		if aborted {
			if cleanupErr := client.abort(); cleanupErr != nil {
				runErr = errors.Join(runErr, cleanupErr)
			}
		}
	}()

	if err := client.initialize(ctx); err != nil {
		return err
	}

	reqModel := optionExtraArg(opts.ExtraArgs, agent.ArgModel)
	var resumeRes threadSessionResult
	resumeParams := newThreadResumeParams(opts, reqModel)
	if err := client.call(ctx, appServerMethodThreadResume, resumeParams, &resumeRes); err != nil {
		return err
	}
	if err := validateThreadSessionResult(resumeRes, opts.SessionID, opts.WorkDir, reqModel, true); err != nil {
		return err
	}

	effectiveModel := reqModel
	if effectiveModel == "" {
		effectiveModel = strings.TrimSpace(resumeRes.Model)
	}
	effort := optionExtraArg(opts.ExtraArgs, agent.ArgEffort)
	updateParams := threadSettingsUpdateParams{
		ThreadID:          opts.SessionID,
		CollaborationMode: buildCollaborationMode("default", effectiveModel, effort),
	}
	if err := client.call(ctx, appServerMethodSettingsUpdate, updateParams, nil); err != nil {
		return err
	}

	if err := waitDefaultSettingsUpdated(ctx, client, opts.SessionID); err != nil {
		return err
	}

	aborted = false
	if waitErr := client.closeClean(appServerShutdownGrace); waitErr != nil {
		return fmt.Errorf("codex app-server default mode exit error: %w", waitErr)
	}
	return ctx.Err()
}

func waitDefaultSettingsUpdated(ctx context.Context, client *appServerClient, expectedThreadID string) error {
	for {
		select {
		case msg := <-client.eventsCh:
			done, err := handleDefaultSettingsMsg(client, msg, expectedThreadID)
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		case <-client.doneCh:
			for {
				select {
				case msg := <-client.eventsCh:
					done, err := handleDefaultSettingsMsg(client, msg, expectedThreadID)
					if err != nil {
						return err
					}
					if done {
						return nil
					}
				default:
					if err := client.getReadErr(); err != nil {
						return err
					}
					return errors.New("codex app-server exited before confirming default collaborationMode")
				}
			}
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func handleDefaultSettingsMsg(client *appServerClient, msg rpcMessage, expectedThreadID string) (bool, error) {
	if isServerRequest(msg) {
		_ = client.replyError(msg.ID, appServerErrUnsupportedCode, "codex app-server: unexpected server request during mode reset")
		return false, errors.New("codex app-server: unexpected server request during mode reset")
	}
	if msg.Method != appServerMethodSettingsUpdated {
		return false, nil
	}
	var p threadSettingsUpdatedParams
	if err := json.Unmarshal(msg.Params, &p); err != nil {
		return false, nil
	}
	if p.ThreadID == expectedThreadID && p.ThreadSettings.CollaborationMode.Mode == "default" {
		return true, nil
	}
	return false, nil
}
