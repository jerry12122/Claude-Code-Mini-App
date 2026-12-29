package codex

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
)

func (r *Runner) runChatAppServer(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) (runErr error) {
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
	threadID, effectiveModel, effort, err := openChatThread(setupCtx, client, opts)
	if err != nil {
		return chatSetupError(client, err)
	}

	st := &appServerTurnState{
		threadID:      threadID,
		streamedItems: make(map[string]bool),
	}
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: threadID, Model: model.AgentSnapshot(model.InfoFromStream(agent.TypeCodex, effectiveModel))})

	turnID, err := startChatTurn(setupCtx, client, opts, threadID, effectiveModel, effort)
	cancelSetup()
	if err != nil {
		return chatSetupError(client, err)
	}
	st.turnID = turnID

	stopReject()
	stopSteer := startCodexSteerPump(ctx, client, threadID, turnID, opts, closeSteer)
	defer stopSteer()

	if err := driveChatTurnLoop(ctx, client, st, cb); err != nil {
		return err
	}

	aborted = false
	cb(agent.Event{Type: agent.EventDone, SessionID: threadID})
	if waitErr := client.closeClean(appServerShutdownGrace); waitErr != nil {
		slog.Info("[codex] 一般聊天回合已完成，關閉 app-server 失敗", "err", waitErr)
		_ = client.abort()
	}
	return ctx.Err()
}

func chatSetupError(client *appServerClient, err error) error {
	if err == nil {
		return nil
	}
	if client == nil {
		return err
	}
	if stderr := strings.TrimSpace(client.stderrText()); stderr != "" {
		return classifyRunnerError(stderr, err)
	}
	return err
}

func openChatThread(ctx context.Context, client *appServerClient, opts agent.RunOptions) (string, string, string, error) {
	if err := client.initialize(ctx); err != nil {
		return "", "", "", err
	}
	if opts.Side {
		return openSideThread(ctx, client, opts)
	}
	reqModel := optionExtraArg(opts.ExtraArgs, agent.ArgModel)
	reqEffort := optionExtraArg(opts.ExtraArgs, agent.ArgEffort)
	model, effort := reqModel, reqEffort
	if model == "" || effort == "" {
		defModel, defEffort := readChatConfigDefaults(ctx, client, opts.WorkDir)
		if model == "" {
			model = defModel
		}
		if effort == "" {
			effort = defEffort
		}
	}
	var res threadSessionResult
	isResume := opts.SessionID != ""
	if isResume {
		params := threadResumeParams{
			ThreadID:              opts.SessionID,
			Model:                 model,
			CWD:                   opts.WorkDir,
			ApprovalPolicy:        "never",
			DeveloperInstructions: opts.SystemInstruction,
			ExcludeTurns:          true,
		}
		if err := client.call(ctx, appServerMethodThreadResume, params, &res); err != nil {
			return "", "", "", err
		}
	} else {
		params := threadStartParams{
			Model:                 model,
			CWD:                   opts.WorkDir,
			ApprovalPolicy:        "never",
			DeveloperInstructions: opts.SystemInstruction,
		}
		if err := client.call(ctx, appServerMethodThreadStart, params, &res); err != nil {
			return "", "", "", err
		}
	}
	if err := validateChatThreadSessionResult(res, opts.SessionID, opts.WorkDir, model, isResume); err != nil {
		return "", "", "", err
	}
	if model == "" {
		model = strings.TrimSpace(res.Model)
	}
	return res.Thread.ID, model, effort, nil
}

func startChatTurn(ctx context.Context, client *appServerClient, opts agent.RunOptions, threadID, model, effort string) (string, error) {
	sandbox := "dangerFullAccess"
	if opts.Side {
		sandbox = "readOnly"
	}
	params := turnStartParams{
		ThreadID: threadID,
		Input: []turnInputTextItem{
			{Type: "text", Text: opts.Prompt, TextElements: []any{}},
		},
		Model:          model,
		Effort:         effort,
		ApprovalPolicy: "never",
		SandboxPolicy:  &sandboxPolicy{Type: sandbox},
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
			if st.terminalSeen && st.terminalStatus == "completed" {
				return nil
			}
			if st.lastErrMsg != "" {
				return errors.New(st.lastErrMsg)
			}
			if err := client.getReadErr(); err != nil {
				return classifyRunnerError(client.stderrText(), err)
			}
			return classifyRunnerError(client.stderrText(), errors.New("codex app-server exited before turn/completed"))
		case <-ctx.Done():
		}
	}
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
		slog.Info("[codex] 一般聊天工作目錄與 app-server 回報不一致", "got", res.CWD, "want", expectedWorkDir)
	}
	if expectedModel != "" && res.Model != "" && res.Model != expectedModel {
		slog.Info("[codex] 一般聊天模型與 app-server 回報不一致", "got", res.Model, "want", expectedModel)
	}
	if res.ApprovalPolicy != "" && res.ApprovalPolicy != "never" {
		return fmt.Errorf("codex app-server approvalPolicy mismatch: %q", res.ApprovalPolicy)
	}
	return nil
}
