package ws

import (
	"errors"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

var (
	ErrInstructionConflict = errors.New("原生指令與 CLI system prompt 參數請擇一使用")
	ErrInstructionTooLong  = errors.New("全域與專屬指令合併後最多 16384 UTF-8 bytes")
)

// CreateSession saves the current global instruction alongside the session's own instruction.
func CreateSession(database *db.DB, session db.Session) (*db.Session, error) {
	if session.AgentType == "" {
		session.AgentType = agent.TypeClaude
	}
	if session.AgentType != agent.TypeTelegram && session.InputMode != "shell" {
		global, err := database.GetGlobalInstruction()
		if err != nil {
			return nil, err
		}
		session.GlobalInstruction = global
	}
	session.SystemInstruction = strings.TrimSpace(session.SystemInstruction)
	if session.GlobalInstruction.Mode == db.GlobalInstructionNative && session.GlobalInstruction.Text != "" &&
		len(nativeSystemInstruction(&session)) > db.MaxSystemInstructionBytes {
		return nil, ErrInstructionTooLong
	}
	if err := ValidateInstructionArgs(&session, session.CliExtraArgs); err != nil {
		return nil, err
	}
	if session.CodexMode != "" {
		if session.AgentType != agent.TypeCodex {
			return nil, db.ErrCodexModeUnsupported
		}
		if !db.ValidCodexMode(session.CodexMode) {
			return nil, db.ErrInvalidCodexMode
		}
	}
	if session.AgentType == agent.TypeTelegram {
		session.AgentProfile = ""
	} else {
		name, err := normalizeSessionAccount(session.AgentType, strings.TrimSpace(session.AgentProfile))
		if err != nil {
			return nil, err
		}
		session.AgentProfile = name
	}
	return database.CreateSessionRecord(session)
}

func nativeSystemInstruction(s *db.Session) string {
	g := s.GlobalInstruction
	if g.Mode != db.GlobalInstructionNative || g.Text == "" || !agent.SupportsSystemInstruction(s.AgentType) {
		return s.SystemInstruction
	}
	if s.SystemInstruction == "" {
		return g.Text
	}
	return g.Text + "\n\n" + s.SystemInstruction
}

func ValidateInstructionArgs(s *db.Session, args []string) error {
	if s.AgentType != agent.TypeClaude || nativeSystemInstruction(s) == "" {
		return nil
	}
	if hasSystemPromptArg(args) {
		return ErrInstructionConflict
	}
	return nil
}

// hasSystemPromptArg 回報使用者自訂的 Claude 參數是否已指定 system prompt。
func hasSystemPromptArg(args []string) bool {
	for _, arg := range args {
		flag, _, _ := strings.Cut(arg, "=")
		switch flag {
		case "--system-prompt", "--system-prompt-file", "--append-system-prompt", "--append-system-prompt-file":
			return true
		}
	}
	return false
}
