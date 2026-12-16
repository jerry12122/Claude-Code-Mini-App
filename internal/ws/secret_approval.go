// 臨時密文傳輸：指令核准。直譯器類指令在啟動前要使用者看過完整指令並按核准；
// 核准綁定「指令摘要」且只能用一次，所以引數一改就要重新核准。

package ws

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var (
	approvalTimeout = 180 * time.Second // 未回應視為拒絕；var：測試縮短用
	approvalKeep    = 10 * time.Minute  // 已核准但未使用的最長保留時間
)

var errUnknownApproval = errors.New("核准不存在、已逾時或已處理")

// CommandSpec 是核准綁定的指令內容；Injection 為 "stdin" 或 "env:NAME"。
type CommandSpec struct {
	SecretID   string   `json:"secret_id"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Injection  string   `json:"injection"`
	WorkDir    string   `json:"work_dir"`
}

func (c CommandSpec) digest() string {
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// commandApprovalMsg 是 command_approval／command_approval_done 的內容。
type commandApprovalMsg struct {
	ApprovalID string   `json:"approval_id"`
	SecretID   string   `json:"secret_id,omitempty"`
	Executable string   `json:"executable,omitempty"`
	Args       []string `json:"args,omitempty"`
	Injection  string   `json:"injection,omitempty"`
	WorkDir    string   `json:"work_dir,omitempty"`
	ExpiresAt  int64    `json:"expires_at,omitempty"` // Unix 毫秒
	Status     string   `json:"status,omitempty"`     // 只有 done 帶：approved／denied
}

type commandApproval struct {
	id, sessionID, digest string
	spec                  CommandSpec
	state                 string // pending | approved | denied
	expires               time.Time
	timer                 *time.Timer
}

func (a *commandApproval) msg() *commandApprovalMsg {
	return &commandApprovalMsg{
		ApprovalID: a.id, SecretID: a.spec.SecretID, Executable: a.spec.Executable, Args: a.spec.Args,
		Injection: a.spec.Injection, WorkDir: a.spec.WorkDir, ExpiresAt: a.expires.UnixMilli(),
	}
}

// ApprovalResult 的 Status：approved（放行這一次）、approval_pending、denied，或 busy（待決定的核准已達上限）。
type ApprovalResult struct {
	Status     string
	ApprovalID string
}

// RequestCommandApproval 在 run_with_secret 遇到直譯器時呼叫，永不阻塞。
// 帶 approvalID 且與該指令相符、已核准：放行並用盡。待決定：回同一個 pending。已拒絕或逾時：回 denied（回報一次）。
// 其餘（沒帶、指令改變、核准已用盡或已清除）：建立新核准並顯示卡片；相同指令已有待決定的就沿用，不重複建卡。
func RequestCommandApproval(sessionID string, spec CommandSpec, approvalID string) ApprovalResult {
	s := secrets
	d := spec.digest()
	s.mu.Lock()
	if a := s.approvals[approvalID]; a != nil && approvalID != "" && a.sessionID == sessionID && a.digest == d {
		switch a.state {
		case "approved":
			s.dropApprovalLocked(a)
			s.mu.Unlock()
			return ApprovalResult{Status: "approved", ApprovalID: a.id}
		case "denied":
			s.dropApprovalLocked(a)
			s.mu.Unlock()
			return ApprovalResult{Status: "denied", ApprovalID: a.id}
		default:
			s.mu.Unlock()
			return ApprovalResult{Status: "approval_pending", ApprovalID: a.id}
		}
	}
	for _, a := range s.approvals {
		if a.state == "pending" && a.sessionID == sessionID && a.digest == d {
			s.mu.Unlock()
			return ApprovalResult{Status: "approval_pending", ApprovalID: a.id}
		}
	}
	pending := 0
	for _, a := range s.approvals {
		if a.state == "pending" {
			pending++
		}
	}
	if pending >= maxPendingPrompts {
		s.mu.Unlock()
		return ApprovalResult{Status: "busy"}
	}
	a := &commandApproval{id: newPromptID(), sessionID: sessionID, digest: d, spec: spec, state: "pending",
		expires: time.Now().Add(approvalTimeout)}
	a.timer = time.AfterFunc(approvalTimeout, func() { s.settle(a.id, "denied") })
	s.approvals[a.id] = a
	s.mu.Unlock()
	s.notify(sessionID, serverMsg{Type: "command_approval", Approval: a.msg()})
	return ApprovalResult{Status: "approval_pending", ApprovalID: a.id}
}

func (s *secretState) dropApprovalLocked(a *commandApproval) {
	a.timer.Stop()
	delete(s.approvals, a.id)
}

// settle 把待決定的核准定案為 approved／denied，通知畫面，並安排未使用時的清除。
func (s *secretState) settle(id, status string) bool {
	s.mu.Lock()
	a := s.approvals[id]
	if a == nil || a.state != "pending" {
		s.mu.Unlock()
		return false
	}
	a.state = status
	a.timer.Stop()
	a.timer = time.AfterFunc(approvalKeep, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if cur := s.approvals[id]; cur == a {
			delete(s.approvals, id)
		}
	})
	s.mu.Unlock()
	s.notify(a.sessionID, serverMsg{Type: "command_approval_done", Approval: &commandApprovalMsg{ApprovalID: id, Status: status}})
	return true
}

// DecideCommandApproval 由擁有者連線呼叫；sessionID 必須是核准所屬的 session。
func DecideCommandApproval(sessionID, approvalID string, allow bool) error {
	s := secrets
	s.mu.Lock()
	a := s.approvals[approvalID]
	ok := a != nil && a.sessionID == sessionID && a.state == "pending"
	s.mu.Unlock()
	if !ok {
		return errUnknownApproval
	}
	status := "denied"
	if allow {
		status = "approved"
	}
	if !s.settle(approvalID, status) {
		return errUnknownApproval
	}
	return nil
}

// PendingCommandApprovals 回傳該 session 仍待決定的核准，供重連補送卡片。
func PendingCommandApprovals(sessionID string) []commandApprovalMsg {
	s := secrets
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []commandApprovalMsg
	for _, a := range s.approvals {
		if a.sessionID == sessionID && a.state == "pending" {
			out = append(out, *a.msg())
		}
	}
	return out
}
