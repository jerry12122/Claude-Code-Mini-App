package taskrules

import "errors"

// 資料庫只存 phase；畫面用的 state 由 ScreenState 算出。
const (
	PhaseQueued  = "queued"
	PhaseActive  = "active"
	PhaseDone    = "done"
	PhaseStopped = "stopped"

	StateQueued   = "queued"
	StateRunning  = "running"
	StateNeedsYou = "needs_you"
	StateResult   = "result"
	StateDone     = "done"
	StateStopped  = "stopped"

	// 會話狀態字串與現有 sessions.status 相同，本套件不 import db。
	SessionIdle                 = "idle"
	SessionRunning              = "running"
	SessionAwaitingConfirm      = "awaiting_confirm"
	SessionAwaitingInput        = "awaiting_input"
	SessionAwaitingShellConfirm = "awaiting_shell_confirm"
)

var (
	// ErrIllegalTransition 表示這次階段變更不在允許清單裡。
	ErrIllegalTransition = errors.New("taskrules: illegal phase transition")
	// ErrUnknownPhase 表示 from 或 to 不是四種任務階段之一。
	ErrUnknownPhase = errors.New("taskrules: unknown phase")
)

// ScreenState 由任務階段加會話狀態算出畫面六態。
// hasResult 表示任務已有結論；phase 不是 active 時會話狀態不影響結果。
func ScreenState(phase, sessionStatus string, hasResult bool) string {
	switch phase {
	case PhaseQueued:
		return StateQueued
	case PhaseDone:
		return StateDone
	case PhaseStopped:
		return StateStopped
	case PhaseActive:
		return activeScreenState(sessionStatus, hasResult)
	default:
		return ""
	}
}

func activeScreenState(sessionStatus string, hasResult bool) string {
	switch sessionStatus {
	case SessionRunning:
		return StateRunning
	case SessionAwaitingConfirm, SessionAwaitingInput, SessionAwaitingShellConfirm:
		return StateNeedsYou
	case SessionIdle:
		if hasResult {
			return StateResult
		}
		// 已開始但還沒寫入結論：畫面仍算執行中，避免空白階段。
		return StateRunning
	default:
		return StateRunning
	}
}

// CanTransition 回報 from → to 是否為合法階段變更。同一階段視為合法空操作。
func CanTransition(from, to string) bool {
	return Transition(from, to) == nil
}

// Transition 檢查階段變更。不合法或未知階段回傳錯誤，呼叫端不得寫入。
func Transition(from, to string) error {
	if !knownPhase(from) || !knownPhase(to) {
		return ErrUnknownPhase
	}
	if from == to {
		return nil
	}
	if allowedTransition(from, to) {
		return nil
	}
	return ErrIllegalTransition
}

func knownPhase(phase string) bool {
	switch phase {
	case PhaseQueued, PhaseActive, PhaseDone, PhaseStopped:
		return true
	default:
		return false
	}
}

// 允許的變更對應開始、取消、結案、重開，以及停止後重試排隊。
func allowedTransition(from, to string) bool {
	switch from {
	case PhaseQueued:
		return to == PhaseActive || to == PhaseStopped
	case PhaseActive:
		return to == PhaseDone || to == PhaseStopped
	case PhaseDone:
		return to == PhaseActive
	case PhaseStopped:
		return to == PhaseActive || to == PhaseQueued
	default:
		return false
	}
}
