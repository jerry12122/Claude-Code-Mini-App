package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/media"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
)

type acpRunState struct {
	mu        sync.Mutex
	active    bool
	sessionID string
	text      string
	thinking  string
	started   bool
	tools     map[string]*agent.ToolCall
	completed map[string]bool
	images    media.TurnImages
	cb        agent.EventCallback
	client    *acpClient
}

func (r *Runner) runACP(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) (retErr error) {
	state := &acpRunState{cb: cb, tools: make(map[string]*agent.ToolCall), completed: make(map[string]bool)}
	defer func() {
		if retErr != nil {
			cb(agent.Event{Type: agent.EventError, SessionID: state.sessionID, Err: retErr})
		}
	}()
	opts.OnSteerClosed = onceACPSteerClosed(opts.OnSteerClosed)
	defer func() {
		if opts.OnSteerClosed != nil {
			opts.OnSteerClosed()
		}
	}()
	stopReject := startACPSteerRejector(ctx, opts)
	defer stopReject()
	c, err := startACP(ctx, opts, acpHandlers{notification: state.update, request: func(pctx context.Context, msg acpMessage) (any, error) {
		return state.permission(pctx, opts.RequestPermission, msg)
	}})
	if err != nil {
		return err
	}
	state.client = c
	defer func() {
		state.mu.Lock()
		state.active = false
		state.mu.Unlock()
		if err := c.close(); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()
	if err := c.initializeACP(ctx, opts); err != nil {
		return err
	}
	sess, err := c.openACPSession(ctx, opts)
	loadFailed := false
	if err != nil && opts.SessionID != "" && errors.Is(err, ErrACPSessionLoad) {
		slog.Info("[antigravity] ACP session/load failed; opening a new session", "old_session_id", opts.SessionID, "err", err)
		fresh := opts
		fresh.SessionID = ""
		sess, err = c.openACPSession(ctx, fresh)
		if err == nil {
			loadFailed = true
			opts.Prompt = resumeAfterLoadFailure(opts)
		}
	}
	if err != nil {
		return err
	}
	c.setSessionID(sess.SessionID)
	state.mu.Lock()
	state.sessionID = sess.SessionID
	cb(agent.Event{Type: agent.EventSessionInit, SessionID: sess.SessionID, Model: model.AgentSnapshot(model.InfoFromStream(agent.TypeAntigravity, sess.currentModel(opts.ExtraArgs)))})
	// All load replay has been consumed before the load response. Only this
	// turn's prompt is allowed to contribute text, thought or tool events.
	state.active = true
	state.mu.Unlock()
	if loadFailed {
		state.emitLoadFailureNotice()
	}
	stopReject()
	raw, err := c.promptTurn(ctx, sess.SessionID, opts, cb)
	state.mu.Lock()
	state.active = false
	text := state.text
	state.mu.Unlock()
	if err != nil {
		return fmt.Errorf("antigravity ACP prompt failed; verify agy login if needed: %w", err)
	}
	var result struct {
		StopReason string `json:"stopReason"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return errors.New("antigravity ACP returned an invalid prompt result")
	}
	switch result.StopReason {
	case "end_turn", "max_tokens", "max_turn_requests", "refusal":
	case "cancelled":
		return context.Canceled
	default:
		return errors.New("antigravity ACP prompt returned an unsupported stop reason")
	}
	if err := ctx.Err(); err != nil {
		c.abort(err)
		return err
	}
	if err := c.finish(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cb(agent.Event{Type: agent.EventDone, SessionID: sess.SessionID, ResultText: text})
	return nil
}

type acpUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content"`
	ToolCallID    string          `json:"toolCallId"`
	Title         string          `json:"title"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	RawInput      json.RawMessage `json:"rawInput"`
	RawOutput     json.RawMessage `json:"rawOutput"`
}

func acpText(raw json.RawMessage) string {
	var block struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &block) == nil && block.Type == "text" {
		return block.Text
	}
	return ""
}

func acpToolText(raw json.RawMessage) string {
	var blocks []struct {
		Type    string          `json:"type"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var text strings.Builder
	for _, block := range blocks {
		if block.Type == "content" {
			text.WriteString(acpText(block.Content))
		}
	}
	return text.String()
}

func acpRawToolText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(raw)
}

func (s *acpRunState) update(msg acpMessage) error {
	if msg.Method != "session/update" {
		return nil
	}
	var params struct {
		SessionID string    `json:"sessionId"`
		Update    acpUpdate `json:"update"`
	}
	if json.Unmarshal(msg.Params, &params) != nil {
		return errors.New("antigravity ACP returned an invalid session update")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active {
		return nil
	}
	if params.SessionID != s.sessionID {
		return errors.New("antigravity ACP sent an update for a different session")
	}
	update := params.Update
	switch update.SessionUpdate {
	case "agent_message_chunk":
		text := acpText(update.Content)
		if text == "" {
			return nil
		}
		if !s.started {
			s.started = true
			s.cb(agent.Event{Type: agent.EventStreamStart})
		}
		s.text += text
		s.cb(agent.Event{Type: agent.EventDelta, Text: text})
	case "agent_thought_chunk":
		s.thinking += acpText(update.Content)
		s.cb(agent.Event{Type: agent.EventThinking, Text: s.thinking})
		s.cb(agent.Event{Type: agent.EventActivity, Text: "思考中"})
	case "tool_call", "tool_call_update":
		if update.ToolCallID == "" {
			return errors.New("antigravity ACP tool update omitted its identifier")
		}
		tool := s.tools[update.ToolCallID]
		if tool == nil {
			tool = &agent.ToolCall{CallID: update.ToolCallID, Name: update.Title}
			if tool.Name == "" {
				tool.Name = update.Kind
			}
			if tool.Name == "" {
				tool.Name = "Tool"
			}
			s.tools[update.ToolCallID] = tool
			tool.Arguments = update.RawInput
			copy := *tool
			s.cb(agent.Event{Type: agent.EventToolStarted, Tool: &copy})
			s.cb(agent.Event{Type: agent.EventActivity, Text: "執行工具：" + tool.Name})
		}
		if update.Title != "" {
			tool.Name = update.Title
		}
		if len(update.RawInput) > 0 {
			tool.Arguments = update.RawInput
		}
		if output := acpToolText(update.Content); output != "" {
			tool.Output = output
		} else if output := acpRawToolText(update.RawOutput); output != "" {
			tool.Output = output
		}
		if update.Status == "completed" || update.Status == "failed" {
			if s.completed[tool.CallID] {
				return nil
			}
			s.completed[tool.CallID] = true
			tool.OK = update.Status == "completed"
			if !tool.OK {
				tool.ErrMessage = "antigravity tool failed"
			}
			copy := *tool
			s.cb(agent.Event{Type: agent.EventToolCompleted, Tool: &copy})
			if tool.OK {
				s.showImages(update.Kind, tool)
			}
		}
	}
	return nil
}

func (s *acpRunState) permission(ctx context.Context, callback func(context.Context, agent.PermissionRequest) string, msg acpMessage) (any, error) {
	if msg.Method != "session/request_permission" {
		return nil, errors.New("antigravity ACP requested an unsupported client interaction; cancel it in agy and retry")
	}
	var params struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			ToolCallID string          `json:"toolCallId"`
			Title      string          `json:"title"`
			RawInput   json.RawMessage `json:"rawInput"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	if json.Unmarshal(msg.Params, &params) != nil {
		return nil, errors.New("antigravity ACP returned an invalid permission request")
	}
	outcome := map[string]any{"outcome": "cancelled"}
	s.mu.Lock()
	active := s.active && params.SessionID == s.sessionID
	s.mu.Unlock()
	if callback != nil && active && ctx.Err() == nil {
		req := agent.PermissionRequest{ToolCallID: params.ToolCall.ToolCallID, Title: params.ToolCall.Title, RawInput: params.ToolCall.RawInput}
		for _, option := range params.Options {
			req.Options = append(req.Options, agent.PermissionOption{OptionID: option.OptionID, Name: option.Name, Kind: option.Kind})
		}
		if s.client != nil {
			s.client.permWaiting.Store(true)
			defer s.client.permWaiting.Store(false)
		}
		wait := permissionWait()
		waitCtx, cancel := context.WithTimeout(ctx, wait)
		selected := callback(waitCtx, req)
		timedOut := errors.Is(waitCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
		cancel()
		if ctx.Err() != nil {
			return map[string]any{"outcome": outcome}, nil
		}
		if timedOut && selected == "" {
			s.emitPermissionTimeoutNotice(params.ToolCall.Title, wait)
			selected = rejectPermissionOption(req.Options)
		}
		if selected != "" {
			for _, option := range params.Options {
				if selected == option.OptionID {
					outcome = map[string]any{"outcome": "selected", "optionId": selected}
					break
				}
			}
		}
	}
	return map[string]any{"outcome": outcome}, nil
}

func rejectPermissionOption(options []agent.PermissionOption) string {
	for _, kind := range []string{"reject_once", "reject_always"} {
		for _, option := range options {
			if option.Kind == kind {
				return option.OptionID
			}
		}
	}
	return ""
}

func (s *acpRunState) emitPermissionTimeoutNotice(title string, wait time.Duration) {
	name := strings.TrimSpace(title)
	if name == "" {
		name = "工具"
	}
	text := "等待授權逾時，已拒絕：" + name
	if mins := int(wait.Round(time.Minute) / time.Minute); mins >= 1 {
		text = fmt.Sprintf("%d 分鐘沒人批准，已拒絕：%s", mins, name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		s.started = true
		s.cb(agent.Event{Type: agent.EventStreamStart})
	}
	line := "\n" + text + "\n"
	s.text += line
	s.cb(agent.Event{Type: agent.EventDelta, Text: line})
}

func (s *acpRunState) emitLoadFailureNotice() {
	line := "\n舊的 agy 對話載入不了，已開新對話並附上最近內容。\n"
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		s.started = true
		s.cb(agent.Event{Type: agent.EventStreamStart})
	}
	s.text += line
	s.cb(agent.Event{Type: agent.EventDelta, Text: line})
}

func resumeAfterLoadFailure(opts agent.RunOptions) string {
	excerpt := ""
	if opts.ExtraArgs != nil {
		excerpt = strings.TrimSpace(opts.ExtraArgs["agy_resume_excerpt"])
	}
	notice := "先前的 agy 對話無法用 ACP 載入，已改開新對話繼續。"
	if excerpt == "" {
		return notice + "\n\n" + opts.Prompt
	}
	return excerpt + opts.Prompt
}
