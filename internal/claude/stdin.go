package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
)

// userStdinMsg 是 --input-format stream-json 寫進 stdin 的一則使用者訊息。
// Priority next：回合中寫入時，CLI 在目前工具批次結束後讀入，不必等整輪結束。
type userStdinMsg struct {
	Type     string        `json:"type"`
	UUID     string        `json:"uuid,omitempty"`
	Priority string        `json:"priority,omitempty"`
	Message  userStdinBody `json:"message"`
}

type userStdinBody struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func encodeUserStdin(text, uuid, priority string) ([]byte, error) {
	msg := userStdinMsg{
		Type: "user",
		UUID: uuid,
		Message: userStdinBody{
			Role:    "user",
			Content: text,
		},
	}
	if priority != "" {
		msg.Priority = priority
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// stdinSession 在一輪 Claude 執行期間保持 stdin 可寫，並追蹤已寫入與已確認的使用者訊息。
// writeMu 只串寫入；mu 保護計數與 pending。寫 pipe 時不可拿 mu，否則讀 stdout 的 noteReplay 會一起卡住。
type stdinSession struct {
	writeMu        sync.Mutex
	mu             sync.Mutex
	w              io.WriteCloser
	closed         bool
	written        int
	replayed       int
	results        int
	pending        map[string]struct{}
	onClose        func()
	firstWriteDone atomic.Bool
}

func newStdinSession(w io.WriteCloser) *stdinSession {
	return &stdinSession{w: w, pending: map[string]struct{}{}}
}

func (s *stdinSession) writeUser(text, priority string) (string, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", fmt.Errorf("stdin 已關閉")
	}
	id := uuid.NewString()
	// 先登記 pending，CLI 若在 Write 返回前就重播，noteReplay 才對得上。
	s.pending[id] = struct{}{}
	s.written++
	s.mu.Unlock()

	line, err := encodeUserStdin(text, id, priority)
	if err != nil {
		s.rollbackWrite(id)
		return "", err
	}
	if _, err := s.w.Write(line); err != nil {
		s.rollbackWrite(id)
		return "", err
	}
	return id, nil
}

func (s *stdinSession) rollbackWrite(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.pending[id]; ok {
		delete(s.pending, id)
		if s.written > 0 {
			s.written--
		}
	}
}

func (s *stdinSession) markFirstWriteDone() { s.firstWriteDone.Store(true) }

func (s *stdinSession) firstPromptReady() bool { return s.firstWriteDone.Load() }

// noteReplay 只承認自己寫入的 uuid。子 agent 或其他 user 重播不算。
func (s *stdinSession) noteReplay(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" {
		return
	}
	if _, ok := s.pending[id]; !ok {
		return
	}
	delete(s.pending, id)
	s.replayed++
}

func (s *stdinSession) noteResult() {
	s.mu.Lock()
	s.results++
	s.mu.Unlock()
}

// readyToClose：已寫入的使用者訊息都看到 replay（或 CLI 沒開 replay 時至少收到同樣次數的 result），
// 且至少有一次 result，就可以關 stdin 讓程序結束。
func (s *stdinSession) readyToClose() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.results == 0 {
		return false
	}
	if s.replayed >= s.written {
		return true
	}
	// 沒有 replay 時，用 result 次數對上已寫入則數；插話若被併進同一輪，可能只有一次 result。
	return s.results >= s.written
}

func (s *stdinSession) close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	cb := s.onClose
	w := s.w
	s.mu.Unlock()
	var err error
	if w != nil {
		err = w.Close()
	}
	if cb != nil {
		cb()
	}
	return err
}

// isUserPromptReplay 判斷這行是 CLI 重播的使用者提示，不是 tool_result。
func isUserPromptReplay(e *StreamEvent) bool {
	if e == nil || e.Type != "user" || e.Message == nil {
		return false
	}
	for _, block := range e.Message.Content {
		if block.Type == "tool_result" {
			return false
		}
	}
	return true
}
