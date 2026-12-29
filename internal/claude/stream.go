package claude

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"log/slog"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// resultCloseWait：收到 result 後若 CLI 仍在等 stdin，這段時間內沒有新事件就關 stdin。
// 插話若被併進同一輪，只會有一次 result；若 CLI 把插話當成下一輪，這段等待期間會再吐事件。
const resultCloseWait = 2 * time.Second

func (s *stdinSession) pumpSteer(ctx context.Context, steer <-chan agent.SteerRequest) {
	for {
		select {
		case <-ctx.Done():
			return
		case req, ok := <-steer:
			if !ok {
				return
			}
			if strings.TrimSpace(req.Text) == "" {
				ackSteer(req, fmt.Errorf("插話是空的"))
				continue
			}
			if req.IsWithdrawn() {
				ackSteer(req, fmt.Errorf("插話已撤回，改排隊"))
				continue
			}
			if !s.firstPromptReady() {
				ackSteer(req, fmt.Errorf("第一則 prompt 尚未寫完，插話改排隊"))
				continue
			}
			if !req.MarkStarted() {
				ackSteer(req, fmt.Errorf("插話已撤回，改排隊"))
				continue
			}
			id, err := s.writeUser(req.Text, "next")
			if err == nil && req.WrittenUUID != nil {
				*req.WrittenUUID = id
			}
			ackSteer(req, err)
			if err != nil {
				slog.Info(fmt.Sprintf("[claude] 寫入插話失敗: %v", err))
				continue
			}
			slog.Info(fmt.Sprintf("[claude] 已寫入插話 (len=%d)", len(req.Text)))
		}
	}
}

// startClaudeSteerRejector 在第一則 prompt 還沒寫完時把插話 Ack 成失敗，避免 deliverSteer 卡住。
func startClaudeSteerRejector(ctx context.Context, steer <-chan agent.SteerRequest) func() {
	if steer == nil {
		return func() {}
	}
	pumpCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-pumpCtx.Done():
				return
			case req, ok := <-steer:
				if !ok {
					return
				}
				if req.IsWithdrawn() {
					ackSteer(req, fmt.Errorf("插話已撤回，改排隊"))
					continue
				}
				ackSteer(req, fmt.Errorf("第一則 prompt 尚未寫完，插話改排隊"))
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

func ackSteer(req agent.SteerRequest, err error) {
	if req.Ack == nil {
		return
	}
	select {
	case req.Ack <- err:
	default:
	}
}

func (r *Runner) readStream(stdout io.Reader, cb agent.EventCallback, opts agent.RunOptions, in *stdinSession) (sessionID string, lineCount int, scanErr error) {
	scanner := bufio.NewScanner(stdout)
	// MCP 截圖 base64 單行可達數 MB；1MB 會讓 Scan 失敗並整行丟棄。
	scanner.Buffer(make([]byte, 1024*1024), 16*1024*1024)

	var st streamState
	st.compact = strings.TrimSpace(opts.Prompt) == "/compact"
	st.expectSession = strings.TrimSpace(opts.SessionID)
	st.holdDone = opts.Steer != nil
	st.onToolUse = opts.OnToolUse
	sessionID = opts.SessionID

	lines := make(chan []byte, 16)
	go func() {
		defer close(lines)
		for scanner.Scan() {
			line := append([]byte(nil), scanner.Bytes()...)
			if len(line) == 0 {
				continue
			}
			lines <- line
		}
	}()

	var idle *time.Timer
	defer func() {
		if idle != nil {
			idle.Stop()
		}
	}()

	for {
		var idleC <-chan time.Time
		if idle != nil {
			idleC = idle.C
		}
		select {
		case line, ok := <-lines:
			if !ok {
				st.flushHeldDone(r, cb)
				return sessionID, lineCount, scanner.Err()
			}
			if idle != nil {
				idle.Stop()
				idle = nil
			}
			lineCount++
			sessionID = r.handleStreamLine(line, lineCount, cb, &st, in, sessionID)
			if opts.Steer != nil && in.resultsSeen() && !in.closedNow() {
				idle = time.NewTimer(resultCloseWait)
			}
		case <-idleC:
			idle = nil
			if in.readyToClose() || in.resultsSeen() {
				slog.Info("[claude] result 後關閉 stdin")
				_ = in.close()
				st.releaseHold(r, cb)
			}
		}
	}
}

func (r *Runner) handleStreamLine(line []byte, lineCount int, cb agent.EventCallback, st *streamState, in *stdinSession, sessionID string) string {
	slog.Debug(fmt.Sprintf("[claude] 收到第 %d 行 (len=%d): %s", lineCount, len(line), truncate(string(line), 200)))
	e, err := ParseEvent(line)
	if err != nil {
		slog.Warn(fmt.Sprintf("[claude] 解析失敗: %v | 原始內容: %s", err, truncate(string(line), 200)))
		return sessionID
	}
	slog.Debug(fmt.Sprintf("[claude] 事件 type=%s subtype=%s", e.Type, e.Subtype))
	if e.Event != nil {
		slog.Debug(fmt.Sprintf("[claude]   └─ API event type=%s", e.Event.Type))
	}
	if e.SessionID != "" {
		sessionID = e.SessionID
		slog.Debug(fmt.Sprintf("[claude]   └─ session_id=%s", e.SessionID))
	}
	if e.IsError {
		slog.Error(fmt.Sprintf("[claude]   └─ IS_ERROR result=%s", e.Result))
	}
	if len(e.PermissionDenials) > 0 {
		slog.Info(fmt.Sprintf("[claude]   └─ permission_denials=%d 項", len(e.PermissionDenials)))
	}
	if isUserPromptReplay(e) {
		in.noteReplay(e.UUID)
		cb(agent.Event{Type: agent.EventPromptReplay, SessionID: sessionID, UUID: e.UUID})
		return sessionID
	}
	if e.Type == "result" {
		in.noteResult()
	}
	r.dispatch(e, cb, st)
	if e.Type == "result" && in.readyToClose() {
		_ = in.close()
		st.releaseHold(r, cb)
	}
	return sessionID
}

func (st *streamState) releaseHold(r *Runner, cb agent.EventCallback) {
	st.flushHeldDone(r, cb)
	st.holdDone = false
}

func (s *stdinSession) resultsSeen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.results > 0
}

func (s *stdinSession) closedNow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}
