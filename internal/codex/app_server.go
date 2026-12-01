package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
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
}

type appServerItemPayload struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	Command  string `json:"command"`
	Query    string `json:"query"`
	Server   string `json:"server"`
	Tool     string `json:"tool"`
	Status   string `json:"status"`
	ExitCode *int   `json:"exitCode"`
	Message  string `json:"message"`
}

func emitNonCancelError(ctx context.Context, cb agent.EventCallback, err error) error {
	if err != nil && ctx.Err() == nil {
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

func (r *Runner) runQuestionsAppServer(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	codexBin, err := ResolveBin()
	if err != nil {
		return emitNonCancelError(ctx, cb, err)
	}

	client, err := startAppServerClient(codexBin, opts.WorkDir, opts.OnStart)
	if err != nil {
		return emitNonCancelError(ctx, cb, err)
	}
	aborted := true
	defer func() {
		if aborted {
			client.abort()
		}
	}()

	threadID, effectiveModel, err := openQuestionsThread(ctx, client, opts)
	if err != nil {
		return emitNonCancelError(ctx, cb, err)
	}

	st := &appServerTurnState{
		threadID:      threadID,
		streamedItems: make(map[string]bool),
	}
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: threadID})

	turnID, err := startPlanTurn(ctx, client, opts, threadID, effectiveModel)
	if err != nil {
		return emitNonCancelError(ctx, cb, err)
	}
	st.turnID = turnID

	if err := drivePlanTurnLoop(ctx, client, st, cb); err != nil {
		return emitNonCancelError(ctx, cb, err)
	}

	aborted = false
	if waitErr := client.closeClean(appServerShutdownGrace); waitErr != nil {
		return emitNonCancelError(ctx, cb, fmt.Errorf("codex app-server exited with error: %w", waitErr))
	}
	if !st.terminalSeen || st.terminalStatus != "completed" {
		return emitNonCancelError(ctx, cb, errors.New("codex app-server: turn did not reach completed status"))
	}
	if st.lastErrMsg != "" {
		return emitNonCancelError(ctx, cb, errors.New(st.lastErrMsg))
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

func drivePlanTurnLoop(ctx context.Context, client *appServerClient, st *appServerTurnState, cb agent.EventCallback) error {
	for {
		select {
		case msg := <-client.eventsCh:
			done, err := handlePlanMessage(client, msg, st, cb)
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
					done, err := handlePlanMessage(client, msg, st, cb)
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
					return errors.New("codex app-server exited before turn/completed")
				}
			}
		case <-ctx.Done():
			intCtx, cancelInt := context.WithTimeout(context.Background(), appServerInterruptGrace)
			defer cancelInt()
			_ = client.call(intCtx, appServerMethodTurnInterrupt, turnInterruptParams{
				ThreadID: st.threadID,
				TurnID:   st.turnID,
			}, nil)
			return ctx.Err()
		}
	}
}

func handlePlanMessage(client *appServerClient, msg rpcMessage, st *appServerTurnState, cb agent.EventCallback) (bool, error) {
	if isServerRequest(msg) {
		msgText := "codex app-server: unsupported server request"
		if msg.Method == appServerMethodRequestUserInput {
			msgText = "codex app-server: requestUserInput is unsupported without question callback"
		}
		_ = client.replyError(msg.ID, appServerErrUnsupportedCode, msgText)
		return false, errors.New(msgText)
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
		text := item.Text
		if text == "" {
			text = "思考中…"
		}
		cb(agent.Event{Type: agent.EventThinking, Text: text})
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
		st.lastErrMsg = truncate(msg, 200)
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
	if err := json.Unmarshal(raw, &p); err != nil {
		return false, nil
	}
	if p.ThreadID != st.threadID || p.Turn.ID != st.turnID {
		return false, nil
	}
	st.terminalSeen = true
	st.terminalStatus = p.Turn.Status
	if p.Turn.Status != "completed" {
		errMsg := fmt.Sprintf("codex app-server turn ended with status %q", p.Turn.Status)
		if p.Turn.Error != nil && strings.TrimSpace(p.Turn.Error.Message) != "" {
			errMsg = truncate(strings.TrimSpace(p.Turn.Error.Message), 200)
		}
		return false, errors.New(errMsg)
	}
	return true, nil
}

func appServerItemActivity(item *appServerItemPayload) string {
	switch item.Type {
	case "commandExecution", "command_execution":
		if cmd := strings.TrimSpace(item.Command); cmd != "" {
			return "執行：" + truncate(cmd, 80)
		}
		return "執行指令"
	case "fileChange", "file_change":
		return "修改檔案"
	case "mcpToolCall", "mcp_tool_call":
		if item.Tool != "" {
			return "呼叫工具：" + item.Tool
		}
		return "呼叫工具"
	case "webSearch", "web_search":
		if q := strings.TrimSpace(item.Query); q != "" {
			return "搜尋：" + truncate(q, 80)
		}
		return "網路搜尋"
	case "reasoning":
		return "思考中"
	default:
		return ""
	}
}

func runSetDefaultCollaborationMode(ctx context.Context, opts agent.RunOptions) error {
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

	client, err := startAppServerClient(codexBin, opts.WorkDir, opts.OnStart)
	if err != nil {
		return err
	}
	aborted := true
	defer func() {
		if aborted {
			client.abort()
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
	return nil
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
