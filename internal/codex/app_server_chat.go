package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"log/slog"
)

const chatSandbox = "danger-full-access"

func (r *Runner) runChatAppServer(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) (runErr error) {
	closeSteer := onceCloseCodexSteer(opts)
	defer closeSteer()
	defer func() { emitNonCancelError(ctx, cb, runErr) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	codexBin, err := ResolveBin()
	if err != nil {
		return err
	}
	if !HasAuthConfig(opts.Account) {
		slog.Info("[codex] 警告：未找到 CODEX_API_KEY 或 ~/.codex/auth.json，仍嘗試執行 app-server")
	}

	client, err := startChatAppServerClient(codexBin, opts.WorkDir, codexEnv(opts.Account), opts.OnStart)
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
	threadID, effectiveModel, err := openChatThread(setupCtx, client, opts)
	if err != nil {
		return err
	}

	st := &appServerTurnState{
		threadID:      threadID,
		streamedItems: make(map[string]bool),
	}
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: threadID})

	turnID, err := startChatTurn(setupCtx, client, opts, threadID, effectiveModel)
	cancelSetup()
	if err != nil {
		return err
	}
	st.turnID = turnID

	stopSteer := startCodexSteerPump(ctx, client, threadID, turnID, opts, closeSteer)
	defer stopSteer()

	if err := driveChatTurnLoop(ctx, client, st, cb); err != nil {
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
	cb(agent.Event{Type: agent.EventDone, SessionID: threadID})
	return nil
}

func openChatThread(ctx context.Context, client *appServerClient, opts agent.RunOptions) (string, string, error) {
	if err := client.initialize(ctx); err != nil {
		return "", "", err
	}
	reqModel := optionExtraArg(opts.ExtraArgs, agent.ArgModel)
	var res threadSessionResult
	isResume := opts.SessionID != ""
	if isResume {
		params := threadResumeParams{
			ThreadID:              opts.SessionID,
			Model:                 reqModel,
			CWD:                   opts.WorkDir,
			ApprovalPolicy:        "never",
			Sandbox:               chatSandbox,
			DeveloperInstructions: opts.SystemInstruction,
			ExcludeTurns:          true,
		}
		if err := client.call(ctx, appServerMethodThreadResume, params, &res); err != nil {
			return "", "", err
		}
	} else {
		params := threadStartParams{
			Model:                 reqModel,
			CWD:                   opts.WorkDir,
			ApprovalPolicy:        "never",
			Sandbox:               chatSandbox,
			DeveloperInstructions: opts.SystemInstruction,
		}
		if err := client.call(ctx, appServerMethodThreadStart, params, &res); err != nil {
			return "", "", err
		}
	}
	if err := validateChatThreadSessionResult(res, opts.SessionID, opts.WorkDir, reqModel, isResume); err != nil {
		return "", "", err
	}
	effectiveModel := reqModel
	if effectiveModel == "" {
		effectiveModel = strings.TrimSpace(res.Model)
	}
	return res.Thread.ID, effectiveModel, nil
}

func startChatTurn(ctx context.Context, client *appServerClient, opts agent.RunOptions, threadID, model string) (string, error) {
	params := turnStartParams{
		ThreadID: threadID,
		Input: []turnInputTextItem{
			{Type: "text", Text: opts.Prompt, TextElements: []any{}},
		},
		Model:  model,
		Effort: optionExtraArg(opts.ExtraArgs, agent.ArgEffort),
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

func driveChatTurnLoop(ctx context.Context, client *appServerClient, st *appServerTurnState, cb agent.EventCallback) error {
	handle := func(msg rpcMessage) (bool, error) {
		return handleChatMessage(client, msg, st, cb)
	}
	for {
		if err := ctx.Err(); err != nil {
			intCtx, cancel := context.WithTimeout(context.Background(), appServerInterruptGrace)
			_ = client.call(intCtx, appServerMethodTurnInterrupt, turnInterruptParams{ThreadID: st.threadID, TurnID: st.turnID}, nil)
			cancel()
			return err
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
		case <-ctx.Done():
		}
	}
}

func handleChatMessage(client *appServerClient, msg rpcMessage, st *appServerTurnState, cb agent.EventCallback) (bool, error) {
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
		handleChatErrorNotification(msg.Params, st)
	case "turn/completed":
		return handleChatTurnCompleted(msg.Params, st)
	}
	return false, nil
}

func handleChatErrorNotification(raw json.RawMessage, st *appServerTurnState) {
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
		st.lastErrMsg = "Codex 回合失敗"
	}
}

func handleChatTurnCompleted(raw json.RawMessage, st *appServerTurnState) (bool, error) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.ThreadID == "" || p.Turn.ID == "" || p.Turn.Status == "" {
		return false, errors.New("Codex 回合終止事件格式無效")
	}
	if p.ThreadID != st.threadID || p.Turn.ID != st.turnID {
		return false, nil
	}
	st.terminalSeen = true
	st.terminalStatus = p.Turn.Status
	if p.Turn.Status != "completed" {
		return false, errors.New("Codex 回合未成功完成")
	}
	return true, nil
}

func validateChatThreadSessionResult(res threadSessionResult, expectedID, expectedWorkDir, expectedModel string, isResume bool) error {
	if isResume {
		if res.Thread.ID != expectedID {
			return fmt.Errorf("codex app-server thread/resume id mismatch: got %q want %q", res.Thread.ID, expectedID)
		}
	} else if res.Thread.ID == "" {
		return errors.New("codex app-server thread/start returned empty thread id")
	}
	if expectedWorkDir != "" && res.CWD != "" && !sameCleanPath(res.CWD, expectedWorkDir) {
		return fmt.Errorf("codex app-server cwd mismatch: got %q want %q", res.CWD, expectedWorkDir)
	}
	if expectedModel != "" && res.Model != "" && res.Model != expectedModel {
		return fmt.Errorf("codex app-server model mismatch: got %q want %q", res.Model, expectedModel)
	}
	if res.ApprovalPolicy != "" && res.ApprovalPolicy != "never" {
		return fmt.Errorf("codex app-server approvalPolicy mismatch: %q", res.ApprovalPolicy)
	}
	return validateSandboxDangerFullAccess(res.Sandbox)
}

func validateSandboxDangerFullAccess(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return errors.New("codex app-server invalid sandbox value")
		}
		if s != "danger-full-access" && s != "dangerFullAccess" {
			return fmt.Errorf("codex app-server sandbox mismatch: %q", s)
		}
		return nil
	}
	var obj struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return errors.New("codex app-server invalid sandbox object")
	}
	if obj.Type != "" && obj.Type != "dangerFullAccess" && obj.Type != "danger-full-access" {
		return fmt.Errorf("codex app-server sandbox mismatch: %q", obj.Type)
	}
	return nil
}
