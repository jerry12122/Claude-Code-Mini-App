package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/proc"
)

const (
	appServerMethodInit             = "initialize"
	appServerMethodInitialized      = "initialized"
	appServerMethodThreadStart      = "thread/start"
	appServerMethodThreadResume     = "thread/resume"
	appServerMethodTurnStart        = "turn/start"
	appServerMethodTurnInterrupt    = "turn/interrupt"
	appServerMethodSettingsUpdate   = "thread/settings/update"
	appServerMethodSettingsUpdated  = "thread/settings/updated"
	appServerMethodRequestUserInput = "item/tool/requestUserInput"

	appServerErrUnsupportedCode = -32601

	// 直接子進程已退出但孫程序仍持有 stdout 時的讀端收束寬限：
	// stopCh 已關閉（closeClean / abort）後僅短暫排空即關閉讀端；消費端仍在等待時於無推進後有界收束。
	appServerShutdownDrainGrace = 50 * time.Millisecond
	appServerPostExitIdleGrace  = 200 * time.Millisecond
	appServerPostExitMaxGrace   = 1500 * time.Millisecond
)

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcErrorObj    `json:"error,omitempty"`
}

type rpcErrorObj struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type initializeParams struct {
	ClientInfo   clientInfoPayload   `json:"clientInfo"`
	Capabilities capabilitiesPayload `json:"capabilities"`
}

type clientInfoPayload struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type capabilitiesPayload struct {
	ExperimentalAPI bool `json:"experimentalApi"`
}

type threadStartParams struct {
	Model                 string `json:"model,omitempty"`
	CWD                   string `json:"cwd,omitempty"`
	ApprovalPolicy        string `json:"approvalPolicy"`
	Sandbox               string `json:"sandbox"`
	DeveloperInstructions string `json:"developerInstructions,omitempty"`
}

type threadResumeParams struct {
	ThreadID       string `json:"threadId"`
	Model          string `json:"model,omitempty"`
	CWD            string `json:"cwd,omitempty"`
	ApprovalPolicy string `json:"approvalPolicy"`
	Sandbox        string `json:"sandbox"`
	ExcludeTurns   bool   `json:"excludeTurns"`
}

type turnInterruptParams struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

type threadSessionResult struct {
	Thread struct {
		ID string `json:"id"`
	} `json:"thread"`
	Model          string          `json:"model"`
	CWD            string          `json:"cwd"`
	ApprovalPolicy string          `json:"approvalPolicy"`
	Sandbox        json.RawMessage `json:"sandbox"`
}

type collaborationModePayload struct {
	Mode     string                    `json:"mode"`
	Settings collaborationModeSettings `json:"settings"`
}

type collaborationModeSettings struct {
	Model                 string  `json:"model"`
	ReasoningEffort       *string `json:"reasoning_effort"`
	DeveloperInstructions *string `json:"developer_instructions"`
}

type turnStartParams struct {
	ThreadID          string                    `json:"threadId"`
	Input             []turnInputTextItem       `json:"input"`
	Model             string                    `json:"model,omitempty"`
	Effort            string                    `json:"effort,omitempty"`
	CollaborationMode *collaborationModePayload `json:"collaborationMode"`
}

type turnInputTextItem struct {
	Type         string `json:"type"`
	Text         string `json:"text"`
	TextElements []any  `json:"text_elements"`
}

type turnStartResult struct {
	Turn struct {
		ID string `json:"id"`
	} `json:"turn"`
}

type threadSettingsUpdateParams struct {
	ThreadID          string                    `json:"threadId"`
	CollaborationMode *collaborationModePayload `json:"collaborationMode"`
}

type threadSettingsUpdatedParams struct {
	ThreadID       string `json:"threadId"`
	ThreadSettings struct {
		CollaborationMode struct {
			Mode string `json:"mode"`
		} `json:"collaborationMode"`
	} `json:"threadSettings"`
}

type appServerClient struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	writeMu sync.Mutex

	nextID    atomic.Int64
	pendingMu sync.Mutex
	pending   map[string]chan rpcMessage

	eventsCh chan rpcMessage
	doneCh   chan struct{}
	stopOnce sync.Once
	stopCh   chan struct{}

	stdoutR         *os.File
	closeStdoutOnce sync.Once
	stdoutClosed    atomic.Bool
	lastReadSeq     atomic.Int64
	sendingEvent    atomic.Bool

	readErrMu sync.Mutex
	readErr   error

	waitErr  error
	waitDone chan struct{}
	reapDone chan struct{}
}

func startAppServerClient(binPath, workDir string, onStart func(pid int)) (*appServerClient, error) {
	cmd := exec.Command(binPath, "app-server")
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = codexEnv()
	// stderr 原先即丟棄；設為 nil 讓 os/exec 直接連接 devnull，不建立 copy goroutine，
	// 避免孫程序繼承 stderr 寫端時觸發 WaitDelay ErrWaitDelay。
	cmd.Stderr = nil
	cmd.SysProcAttr = proc.SysProcAttr()
	cmd.WaitDelay = 5 * time.Second

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("codex app-server stdin pipe: %w", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("codex app-server stdout pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdoutW.Close()
		_ = stdoutR.Close()
		return nil, fmt.Errorf("codex app-server start: %w", err)
	}
	// 父程序必須立即關閉 stdout 寫端，確保直接子進程結束時讀端能感知 EOF（孫程序另行繼承者除外）。
	_ = stdoutW.Close()
	if onStart != nil && cmd.Process != nil {
		onStart(cmd.Process.Pid)
	}

	c := &appServerClient{
		cmd:      cmd,
		stdin:    stdin,
		stdoutR:  stdoutR,
		pending:  make(map[string]chan rpcMessage),
		eventsCh: make(chan rpcMessage, 64),
		doneCh:   make(chan struct{}),
		stopCh:   make(chan struct{}),
		waitDone: make(chan struct{}),
		reapDone: make(chan struct{}),
	}
	go c.readLoopWrap()
	go c.waitProcessLoop()
	return c, nil
}

func (c *appServerClient) readLoopWrap() {
	c.readLoop(c.stdoutR)
	close(c.doneCh)
}

func (c *appServerClient) waitProcessLoop() {
	c.waitErr = c.cmd.Wait()
	close(c.waitDone)
	c.reapStdoutAfterExit()
	close(c.reapDone)
}

// reapStdoutAfterExit 在直接子進程已結束後等待讀端自然 EOF，避免搶關 pipe 遺失已寫入的尾幀；
// 若有孫程序持續持有 stdout write end，則於消費端無積壓且無推進達 IdleGrace（或無積壓持續推進達 MaxGrace）後
// 關閉我們擁有的 stdout 讀端並等待 readLoop 結束。
func (c *appServerClient) reapStdoutAfterExit() {
	defer c.closeStdout()

	select {
	case <-c.doneCh:
		return
	default:
	}

	drainAndClose := func(grace time.Duration) {
		t := time.NewTimer(grace)
		defer t.Stop()
		select {
		case <-c.doneCh:
		case <-t.C:
			c.closeStdout()
			<-c.doneCh
		}
	}

	select {
	case <-c.stopCh:
		drainAndClose(appServerShutdownDrainGrace)
		return
	default:
	}

	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	lastTick := time.Now()
	idleSince := lastTick
	lastSeq := c.lastReadSeq.Load()
	var activeWithoutBacklog time.Duration

	for {
		select {
		case <-c.doneCh:
			return
		case <-c.stopCh:
			drainAndClose(appServerShutdownDrainGrace)
			return
		case <-ticker.C:
			now := time.Now()
			dt := now.Sub(lastTick)
			lastTick = now

			backlogged := len(c.eventsCh) > 0 || c.sendingEvent.Load()
			curSeq := c.lastReadSeq.Load()
			if backlogged {
				// 消費端仍有積壓或 readLoop 正阻塞送入 eventsCh：不算 pipe 閒置，也不計入 MaxGrace。
				lastSeq = curSeq
				idleSince = now
				continue
			}
			if curSeq != lastSeq {
				lastSeq = curSeq
				idleSince = now
			}
			activeWithoutBacklog += dt
			if now.Sub(idleSince) >= appServerPostExitIdleGrace || activeWithoutBacklog >= appServerPostExitMaxGrace {
				c.closeStdout()
				<-c.doneCh
				return
			}
		}
	}
}

func (c *appServerClient) closeStdout() {
	c.closeStdoutOnce.Do(func() {
		c.stdoutClosed.Store(true)
		if c.stdoutR != nil {
			_ = c.stdoutR.Close()
		}
	})
}

func (c *appServerClient) readLoop(stdout io.Reader) {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		c.lastReadSeq.Add(1)
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			// 不在錯誤中重印原始 JSONL 內容，避免洩漏潛在敏感資料。
			c.setReadErr(errors.New("codex app-server: malformed JSON-RPC frame"))
			return
		}
		if idKey, ok := normalizedRPCID(msg.ID); ok && msg.Method == "" {
			c.deliverResponse(idKey, msg)
			continue
		}
		select {
		case <-c.stopCh:
			// 消費端已離開（正常終態或 abort）：繼續排空 stdout 尾幀，避免子進程被 pipe 緩衝區卡死。
			continue
		default:
		}
		c.sendingEvent.Store(true)
		select {
		case c.eventsCh <- msg:
			c.lastReadSeq.Add(1)
			c.sendingEvent.Store(false)
		case <-c.stopCh:
			c.sendingEvent.Store(false)
			continue
		}
	}
	if err := sc.Err(); err != nil && !c.stdoutClosed.Load() {
		c.setReadErr(fmt.Errorf("codex app-server stdout read error: %w", err))
	}
}

func (c *appServerClient) setReadErr(err error) {
	c.readErrMu.Lock()
	defer c.readErrMu.Unlock()
	if c.readErr == nil {
		c.readErr = err
	}
}

func (c *appServerClient) getReadErr() error {
	c.readErrMu.Lock()
	defer c.readErrMu.Unlock()
	return c.readErr
}

func (c *appServerClient) deliverResponse(idKey string, msg rpcMessage) {
	c.pendingMu.Lock()
	ch, ok := c.pending[idKey]
	if ok {
		delete(c.pending, idKey)
	}
	c.pendingMu.Unlock()
	if ok {
		ch <- msg
	}
}

func (c *appServerClient) call(ctx context.Context, method string, params any, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	idNum := c.nextID.Add(1)
	idKey := strconv.FormatInt(idNum, 10)
	ch := make(chan rpcMessage, 1)

	c.pendingMu.Lock()
	c.pending[idKey] = ch
	c.pendingMu.Unlock()
	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, idKey)
		c.pendingMu.Unlock()
	}()

	req := map[string]any{
		"id":     idNum,
		"method": method,
	}
	if params != nil {
		req["params"] = params
	}
	if err := c.writeJSON(req); err != nil {
		return fmt.Errorf("codex app-server send %s: %w", method, err)
	}

	select {
	case resp := <-ch:
		return decodeRPCResponse(method, resp, out)
	case <-c.doneCh:
		select {
		case resp := <-ch:
			return decodeRPCResponse(method, resp, out)
		default:
		}
		if err := c.getReadErr(); err != nil {
			return err
		}
		return fmt.Errorf("codex app-server exited unexpectedly waiting for %s", method)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func decodeRPCResponse(method string, resp rpcMessage, out any) error {
	if resp.Error != nil {
		return fmt.Errorf("codex app-server %s rpc error (%d): %s", method, resp.Error.Code, truncate(resp.Error.Message, 200))
	}
	if out != nil && len(bytes.TrimSpace(resp.Result)) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("codex app-server decode %s result: %w", method, err)
		}
	}
	return nil
}

func (c *appServerClient) notify(method string, params any) error {
	msg := map[string]any{"method": method}
	if params != nil {
		msg["params"] = params
	}
	return c.writeJSON(msg)
}

func (c *appServerClient) replyError(id json.RawMessage, code int, message string) error {
	trimmed := bytes.TrimSpace(id)
	if len(trimmed) == 0 {
		return errors.New("codex app-server: empty request id")
	}
	return c.writeJSON(map[string]any{
		"id": json.RawMessage(trimmed),
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}

func (c *appServerClient) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(append(data, '\n'))
	return err
}

func (c *appServerClient) closeClean(grace time.Duration) error {
	return c.shutdownWithGrace(grace)
}

func (c *appServerClient) abort() {
	_ = c.shutdownWithGrace(100 * time.Millisecond)
}

func (c *appServerClient) stop() {
	c.stopOnce.Do(func() {
		close(c.stopCh)
	})
}

func (c *appServerClient) shutdownWithGrace(grace time.Duration) error {
	// 消費端已離開（正常終態或 abort），先關閉 stopCh 解除 readLoop 在 eventsCh 的阻塞。
	c.stop()

	c.writeMu.Lock()
	_ = c.stdin.Close()
	c.writeMu.Unlock()

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-c.waitDone:
	case <-timer.C:
		if c.cmd != nil && c.cmd.Process != nil {
			if err := proc.KillTree(c.cmd.Process.Pid); err != nil {
				_ = c.cmd.Process.Kill()
			}
		}
		<-c.waitDone
	}
	<-c.reapDone
	<-c.doneCh
	return c.waitErr
}

func (c *appServerClient) initialize(ctx context.Context) error {
	params := initializeParams{
		ClientInfo: clientInfoPayload{
			Name:    "claude-miniapp",
			Version: "0.1.0",
		},
		Capabilities: capabilitiesPayload{ExperimentalAPI: true},
	}
	if err := c.call(ctx, appServerMethodInit, params, nil); err != nil {
		return err
	}
	if err := c.notify(appServerMethodInitialized, nil); err != nil {
		return fmt.Errorf("codex app-server send initialized: %w", err)
	}
	return nil
}

func normalizedRPCID(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	return string(trimmed), true
}

func isServerRequest(msg rpcMessage) bool {
	if msg.Method == "" {
		return false
	}
	_, ok := normalizedRPCID(msg.ID)
	return ok
}

func validateThreadSessionResult(res threadSessionResult, expectedID, expectedWorkDir, expectedModel string, isResume bool) error {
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
	return validateSandboxReadOnly(res.Sandbox)
}

func validateSandboxReadOnly(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return errors.New("codex app-server invalid sandbox value")
		}
		if s != "read-only" && s != "readOnly" {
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
	if obj.Type != "" && obj.Type != "readOnly" && obj.Type != "read-only" {
		return fmt.Errorf("codex app-server sandbox mismatch: %q", obj.Type)
	}
	return nil
}

func sameCleanPath(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func buildCollaborationMode(mode, model, effort string) *collaborationModePayload {
	var effortPtr *string
	if strings.TrimSpace(effort) != "" {
		e := strings.TrimSpace(effort)
		effortPtr = &e
	}
	return &collaborationModePayload{
		Mode: mode,
		Settings: collaborationModeSettings{
			Model:                 model,
			ReasoningEffort:       effortPtr,
			DeveloperInstructions: nil,
		},
	}
}

func optionExtraArg(opts agentRunExtras, key string) string {
	if opts == nil {
		return ""
	}
	return strings.TrimSpace(opts[key])
}

type agentRunExtras map[string]string
