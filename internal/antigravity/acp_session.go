package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// ErrACPSessionLoad 表示既有 session/load 失敗；呼叫端可改開新 ACP 會話。
var ErrACPSessionLoad = errors.New("antigravity ACP session/load failed")

type acpConfigOption struct {
	ID           string `json:"id"`
	Category     string `json:"category"`
	Type         string `json:"type"`
	CurrentValue string `json:"currentValue"`
	Options      []struct {
		Value string `json:"value"`
	} `json:"options"`
}

type acpSession struct {
	SessionID string `json:"sessionId"`
	Modes     struct {
		CurrentModeID  string `json:"currentModeId"`
		AvailableModes []struct {
			ID string `json:"id"`
		} `json:"availableModes"`
	} `json:"modes"`
	Models struct {
		AvailableModels []struct {
			ModelID string `json:"modelId"`
		} `json:"availableModels"`
	} `json:"models"`
	ConfigOptions []acpConfigOption `json:"configOptions"`
}

func (c *acpClient) setupRequest(ctx context.Context, method string, params any) (json.RawMessage, error) {
	raw, err := c.request(ctx, method, params, acpRequestTimeout)
	if err != nil {
		return nil, fmt.Errorf("antigravity ACP %s failed; verify agy login and update agy if needed: %w", method, err)
	}
	return raw, nil
}

func (c *acpClient) prepareSession(ctx context.Context, opts agent.RunOptions) (*acpSession, error) {
	if err := c.initializeACP(ctx, opts); err != nil {
		return nil, err
	}
	return c.openACPSession(ctx, opts)
}

func (c *acpClient) initializeACP(ctx context.Context, opts agent.RunOptions) error {
	raw, err := c.setupRequest(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]any{"name": "claude-miniapp", "version": "0.1.0"},
	})
	if err != nil {
		return err
	}
	var initialized struct {
		ProtocolVersion   int `json:"protocolVersion"`
		AgentCapabilities struct {
			LoadSession bool `json:"loadSession"`
			Meta        struct {
				Antigravity struct {
					SystemPrompt struct {
						Append bool `json:"append"`
					} `json:"systemPrompt"`
				} `json:"antigravity"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
	}
	if json.Unmarshal(raw, &initialized) != nil || initialized.ProtocolVersion != 1 {
		return errors.New("antigravity ACP initialize response is unsupported; update agy")
	}
	if opts.SystemInstruction != "" && !initialized.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append {
		return errors.New("antigravity ACP lacks system instruction append support; update agy")
	}
	if opts.SessionID != "" && !initialized.AgentCapabilities.LoadSession {
		return errors.New("antigravity ACP lacks session/load support; update agy")
	}
	return nil
}

func (c *acpClient) openACPSession(ctx context.Context, opts agent.RunOptions) (*acpSession, error) {
	cwd := opts.WorkDir
	if cwd == "" {
		cwd = "."
	}
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return nil, errors.New("antigravity ACP cannot resolve working directory")
	}
	params := map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	}
	if opts.SystemInstruction != "" {
		params["_meta"] = map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]any{"append": opts.SystemInstruction}}}
	}
	method := "session/new"
	if opts.SessionID != "" {
		method = "session/load"
		params["sessionId"] = opts.SessionID
	}
	raw, err := c.setupRequest(ctx, method, params)
	if err != nil {
		if method == "session/load" {
			return nil, fmt.Errorf("%w: %v", ErrACPSessionLoad, err)
		}
		return nil, err
	}
	var sess acpSession
	if json.Unmarshal(raw, &sess) != nil || string(raw) == "null" {
		return nil, errors.New("antigravity ACP returned invalid session settings")
	}
	if opts.SessionID != "" {
		// ACP load responses need not contain sessionId. A conflicting ID is an
		// error rather than silently routing the turn to another conversation.
		if sess.SessionID != "" && sess.SessionID != opts.SessionID {
			return nil, errors.New("antigravity ACP loaded a different session")
		}
		sess.SessionID = opts.SessionID
	}
	if sess.SessionID == "" {
		return nil, errors.New("antigravity ACP session/new omitted sessionId")
	}
	if err := c.applySessionOptions(ctx, &sess, opts.ExtraArgs); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (c *acpClient) applySessionOptions(ctx context.Context, sess *acpSession, extra map[string]string) error {
	mode := strings.TrimSpace(extra[agent.ArgPermissionMode])
	switch mode {
	case "", "default":
		mode = "default"
	case "acceptEdits":
		mode = "accept-edits"
	case "plan":
	case "bypassPermissions", "yolo":
		mode = "" // Explicit startup flag, not an inferred permission grant.
	default:
		return errors.New("antigravity ACP does not support the requested permission mode")
	}
	if mode != "" {
		found := false
		for _, available := range sess.Modes.AvailableModes {
			if available.ID == mode {
				found = true
			}
		}
		if !found {
			return errors.New("antigravity ACP does not advertise the requested permission mode")
		}
		if sess.Modes.CurrentModeID != mode {
			if _, err := c.setupRequest(ctx, "session/set_mode", map[string]any{"sessionId": sess.SessionID, "modeId": mode}); err != nil {
				return err
			}
		}
	}
	if model := strings.TrimSpace(extra[agent.ArgModel]); model != "" {
		if optionID, ok := sess.configValue("model", model); ok {
			if err := c.setConfigOption(ctx, sess, optionID, model); err != nil {
				return err
			}
		} else {
			found := false
			for _, available := range sess.Models.AvailableModels {
				if available.ModelID == model {
					found = true
				}
			}
			if !found {
				return errors.New("這個會話存的模型目前的 agy 沒有提供，請在輸入列改選其他模型後再送")
			}
			if _, err := c.setupRequest(ctx, "session/set_model", map[string]any{"sessionId": sess.SessionID, "modelId": model}); err != nil {
				return err
			}
		}
	}
	if effort := strings.TrimSpace(extra[agent.ArgEffort]); effort != "" {
		optionID, ok := sess.configValue("thought_level", effort)
		if !ok {
			return errors.New("這個會話存的推理強度目前的 agy 沒有提供，請改選其他 effort 後再送")
		}
		if err := c.setConfigOption(ctx, sess, optionID, effort); err != nil {
			return err
		}
	}
	return nil
}

func (sess *acpSession) configValue(category, value string) (string, bool) {
	for _, option := range sess.ConfigOptions {
		if option.Type != "select" || (option.Category != category && option.ID != category) {
			continue
		}
		for _, available := range option.Options {
			if available.Value == value {
				return option.ID, true
			}
		}
	}
	return "", false
}

func (c *acpClient) setConfigOption(ctx context.Context, sess *acpSession, id, value string) error {
	raw, err := c.setupRequest(ctx, "session/set_config_option", map[string]any{"sessionId": sess.SessionID, "configId": id, "value": value})
	if err != nil {
		return err
	}
	var result struct {
		ConfigOptions []acpConfigOption `json:"configOptions"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return errors.New("antigravity ACP returned invalid updated settings")
	}
	if result.ConfigOptions != nil {
		sess.ConfigOptions = result.ConfigOptions
	}
	return nil
}

func (c *acpClient) prompt(ctx context.Context, sessionID, text string) (json.RawMessage, error) {
	return c.promptTurn(ctx, sessionID, agent.RunOptions{Prompt: text})
}

func (c *acpClient) promptTurn(ctx context.Context, sessionID string, opts agent.RunOptions) (json.RawMessage, error) {
	type outcome struct {
		raw json.RawMessage
		err error
	}
	done := make(chan outcome, 4)
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	outstanding := 1
	startPrompt := func(text string) {
		go func() {
			// 實際上限由下面的暫停計時決定；這裡給一個遠大於單輪的上限，避免 request 自己先 abort。
			raw, err := c.request(reqCtx, "session/prompt", map[string]any{
				"sessionId": sessionID,
				"prompt":    []any{map[string]any{"type": "text", "text": text}},
			}, 24*time.Hour)
			done <- outcome{raw: raw, err: err}
		}()
	}
	startPrompt(opts.Prompt)
	steer := opts.Steer
	closeSteer := func() {
		if opts.OnSteerClosed != nil {
			opts.OnSteerClosed()
			opts.OnSteerClosed = nil
		}
		steer = nil
	}
	defer closeSteer()
	remaining := promptTimeout()
	last := time.Now()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case o := <-done:
			outstanding--
			if o.err != nil {
				closeSteer()
				return o.raw, o.err
			}
			if outstanding > 0 {
				// agy 收到第二則 session/prompt 時會先結束前一則；回合以最後一則的回覆為準。
				continue
			}
			closeSteer()
			return o.raw, o.err
		case req, ok := <-steer:
			if !ok {
				steer = nil
				continue
			}
			if strings.TrimSpace(req.Text) == "" {
				ackACPSteer(req, errors.New("插話是空的"))
				continue
			}
			if c.permWaiting.Load() {
				ackACPSteer(req, errors.New("等待授權時不能插話"))
				continue
			}
			outstanding++
			startPrompt(req.Text)
			ackACPSteer(req, nil)
		case <-ctx.Done():
			// 先 abort 送 session/cancel，再等 request 收尾。若這裡直接 return，
			// runACP 的 close() 會搶在取消通知之前把傳輸關掉。
			cancel()
			c.abort(ctx.Err())
			drainPromptOutcomes(done, outstanding)
			return nil, ctx.Err()
		case <-tick.C:
			now := time.Now()
			if !c.permWaiting.Load() {
				remaining -= now.Sub(last)
			}
			last = now
			if remaining <= 0 {
				cancel()
				c.abort(context.DeadlineExceeded)
				drainPromptOutcomes(done, outstanding)
				return nil, context.DeadlineExceeded
			}
		}
	}
}
