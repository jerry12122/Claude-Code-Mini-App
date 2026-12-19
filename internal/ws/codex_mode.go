package ws

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/model"
)

var errCodexModeBusy = errors.New("正在切換 Codex 執行模式，請稍後再試")

// 模式切換與分派使用同一把鎖。子程序收束期間保留登記，讓其他連線立即收到 busy。
var codexModeExits sync.Map // session ID → *codexModeExit

type codexModeExit struct{ cancel context.CancelFunc }

const codexCleanupCode = "cleanup_unconfirmed"
const codexCleanupMessage = "無法確認 Codex 工作已停止，此會話無法安全繼續。原對話與佇列仍可查看。請先確認原工作已停止，再開新會話。"

var codexCleanupFailures sync.Map // DB 寫入失敗時仍阻擋此後端的新工作

func codexCleanupBlocked(s *db.Session) bool {
	_, blocked := codexCleanupFailures.Load(s.ID)
	if s.AgentType != agent.TypeCodex {
		return false
	}
	if blocked || s.LastErrorText == codexCleanupMessage || s.LastErrorText == agent.ErrProcessCleanupUnconfirmed.Error() {
		return true
	}
	// A live turn or mode switch still owns this record. After restart there is
	// no such owner, even if the final diagnostic write never made it to SQLite.
	return s.CodexCleanupPending && !taskIsActive(s.ID) && runNowPending(s.ID) == nil && !modeExitPending(s.ID)
}

func runWithCodexCleanupRecord(database *db.DB, sessionID string, run func() error) error {
	if err := database.SetCodexCleanupPending(sessionID, true); err != nil {
		return err
	}
	err := run()
	if !errors.Is(err, agent.ErrProcessCleanupUnconfirmed) {
		if saveErr := database.SetCodexCleanupPending(sessionID, false); saveErr != nil {
			return errors.Join(err, agent.ErrProcessCleanupUnconfirmed, saveErr)
		}
	}
	return err
}

func markCodexCleanupFailure(database *db.DB, sessionID string, err error) {
	codexCleanupFailures.Store(sessionID, struct{}{})
	slog.Error("Codex Plan 程序收束失敗", "session", sessionID, "err", err)
	if saveErr := database.SetSessionLastError(sessionID, codexCleanupMessage); saveErr != nil {
		slog.Error("無法儲存 Codex 收束失敗", "session", sessionID, "err", saveErr)
	}
}

func modeExitPending(sessionID string) bool {
	_, ok := codexModeExits.Load(sessionID)
	return ok
}

func (h *wsConn) startCodexModeExit(s *db.Session, requestID string) {
	runner, err := agent.NewRunner(agent.TypeCodex)
	setter, ok := runner.(interface {
		SetDefaultCollaborationMode(context.Context, agent.RunOptions) error
	})
	if err != nil || !ok {
		h.send(serverMsg{Type: "error", Code: "unsupported", RequestID: requestID, Content: "此 Codex runner 不支援切回一般執行"})
		return
	}
	resolvedModel := s.Model
	if resolvedModel == "" {
		resolvedModel = model.ParseModelFromCliArgs(s.CliExtraArgs)
	}
	account, err := ResolveAccount(s.AgentType, s.AgentProfile)
	if err != nil {
		h.send(serverMsg{Type: "error", Code: "failed", RequestID: requestID, Content: err.Error()})
		return
	}
	opts := agent.RunOptions{
		Account:   account,
		SessionID: s.AgentSessionID,
		WorkDir:   s.WorkDir,
		ExtraArgs: map[string]string{agent.ArgModel: resolvedModel, agent.ArgEffort: s.Effort},
	}
	ctx, cancel := context.WithTimeout(h.connectionCtx, 60*time.Second)
	exit := &codexModeExit{cancel: cancel}
	codexModeExits.Store(h.sessionID, exit)
	release := holdWork()
	go func() {
		defer release()
		defer cancel()
		err := runWithCodexCleanupRecord(h.database, h.sessionID, func() error {
			return setter.SetDefaultCollaborationMode(ctx, opts)
		})
		dl := dispatchLock(h.sessionID)
		dl.Lock()
		defer dl.Unlock()
		if current, ok := codexModeExits.Load(h.sessionID); !ok || current != exit {
			return
		}
		defer codexModeExits.CompareAndDelete(h.sessionID, exit)
		if errors.Is(err, agent.ErrProcessCleanupUnconfirmed) {
			markCodexCleanupFailure(h.database, h.sessionID, err)
			h.send(serverMsg{Type: "error", Code: codexCleanupCode, RequestID: requestID, Content: codexCleanupMessage})
			return
		}
		if err != nil || ctx.Err() != nil {
			h.send(serverMsg{Type: "error", Code: "failed", RequestID: requestID, Content: "Codex 未能確認切回一般執行，請稍後再試"})
			return
		}
		h.commitCodexMode(ctx, s, db.CodexModeExec, requestID)
	}()
}

func (h *wsConn) commitCodexMode(ctx context.Context, s *db.Session, mode, requestID string) {
	if err := h.database.ChangeIdleCodexMode(ctx, s, mode); err != nil {
		h.send(serverMsg{Type: "error", Code: "failed", RequestID: requestID, Content: "無法儲存 Codex 模式，請稍後再試"})
		return
	}
	h.broadcast(serverMsg{Type: "codex_mode_changed", Value: mode, CodexMode: mode, RequestID: requestID})
}

func (h *wsConn) onSetCodexMode(msg clientMsg) {
	if h.isGuest || h.mcpAgent || h.roomWake {
		h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "forbidden", Content: "只有擁有者可以切換 Codex 模式"})
		return
	}
	if h.agentType != agent.TypeCodex {
		h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "invalid", Content: db.ErrCodexModeUnsupported.Error()})
		return
	}
	mode := strings.TrimSpace(msg.Mode)
	if !db.ValidCodexMode(mode) {
		h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "invalid", Content: db.ErrInvalidCodexMode.Error()})
		return
	}
	withWorkAdmission(h.send, msg.RequestID, func() {
		dl := dispatchLock(h.sessionID)
		dl.Lock()
		defer dl.Unlock()
		s, err := h.database.GetSession(h.sessionID)
		if err != nil {
			h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "failed", Content: err.Error()})
			return
		}
		if s.AgentType != agent.TypeCodex {
			h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "invalid", Content: db.ErrCodexModeUnsupported.Error()})
			return
		}
		if codexCleanupBlocked(s) {
			h.send(serverMsg{Type: "error", Code: codexCleanupCode, RequestID: msg.RequestID, Content: codexCleanupMessage})
			return
		}
		_, permWait := permPending(h.sessionID)
		if modeExitPending(h.sessionID) || taskIsActive(h.sessionID) || shellTaskActive(h.sessionID) || runNowPending(h.sessionID) != nil ||
			permWait || questionPending(h.sessionID) != nil || peekShellPending(h.sessionID) != nil ||
			strings.TrimSpace(s.PendingDenials) != "" || strings.TrimSpace(s.ShellPending) != "" || s.Status != db.SessionStatusIdle {
			h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "busy", Content: "請等目前任務或待確認請求結束後再切換 Codex 模式"})
			return
		}
		if qCount, qErr := h.database.CountQueuedMessages(h.sessionID); qErr != nil {
			h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "failed", Content: "無法確認佇列狀態，請稍後再試"})
			return
		} else if qCount > 0 {
			h.send(serverMsg{Type: "error", RequestID: msg.RequestID, Code: "busy", Content: "請先處理或清空佇列後再切換 Codex 模式"})
			return
		}
		curMode := s.CodexMode
		if curMode == "" {
			curMode = db.CodexModeExec
		}
		if curMode == db.CodexModeQuestions && mode == db.CodexModeExec && strings.TrimSpace(s.AgentSessionID) != "" {
			h.startCodexModeExit(s, msg.RequestID)
			return
		}
		h.commitCodexMode(context.Background(), s, mode, msg.RequestID)
	})
}
