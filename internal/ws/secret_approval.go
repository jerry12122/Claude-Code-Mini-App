// 臨時密文傳輸：指令核准。用到密文的指令在啟動前要使用者看過完整指令並按核准。
// 「核准一次」綁定指令摘要，引數一改就要重新核准；「之後不再問」綁定用途（Scope），
// 同一個 session、同一份密文、同一用途不再跳卡，密文過期、撤銷或換新值就失效。
// 開了自動審查時，審查說安全的指令在 run_with_secret 就直接執行，走不到這裡。

package ws

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/vault"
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
	Scope      string   `json:"scope,omitempty"` // 用途；空字串代表只能逐次核准
	ScopeLabel string   `json:"-"`               // 用途的白話說明
	Purpose    string   `json:"-"`               // agent 自己寫的說明，只供顯示

	Review *agent.PermissionReview `json:"-"` // 審查為什麼要使用者決定；nil 代表沒有審查
}

// grantKey 是「之後不再問」的比對鍵。
func (c CommandSpec) grantKey(sessionID string) string {
	b, _ := json.Marshal([]string{sessionID, c.SecretID, c.Injection, c.WorkDir, c.Scope})
	return string(b)
}

func (c CommandSpec) digest() string {
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// commandApprovalMsg 是 command_approval／command_approval_done 的內容。
type commandApprovalMsg struct {
	ApprovalID string                  `json:"approval_id"`
	SecretID   string                  `json:"secret_id,omitempty"`
	Executable string                  `json:"executable,omitempty"`
	Args       []string                `json:"args,omitempty"`
	Injection  string                  `json:"injection,omitempty"`
	WorkDir    string                  `json:"work_dir,omitempty"`
	Remember   string                  `json:"remember,omitempty"` // 「之後不再問」會涵蓋的範圍；空字串代表不提供這個選項
	Purpose    string                  `json:"purpose,omitempty"`
	Review     *agent.PermissionReview `json:"review,omitempty"`
	ExpiresAt  int64                   `json:"expires_at,omitempty"` // Unix 毫秒
	Status     string                  `json:"status,omitempty"`     // 只有 done 帶：approved／denied
}

type commandApproval struct {
	id, sessionID, digest string
	spec                  CommandSpec
	gen                   uint64 // 可記住用途時，核准所屬的那一份密文；0 代表不可記住
	state                 string // pending | approved | denied
	expires               time.Time
	timer                 *time.Timer
}

func (a *commandApproval) msg() *commandApprovalMsg {
	m := &commandApprovalMsg{
		ApprovalID: a.id, SecretID: a.spec.SecretID, Executable: a.spec.Executable, Args: a.spec.Args,
		Injection: a.spec.Injection, WorkDir: a.spec.WorkDir, Purpose: a.spec.Purpose, Review: a.spec.Review, ExpiresAt: a.expires.UnixMilli(),
	}
	if a.gen != 0 {
		m.Remember = a.spec.ScopeLabel
	}
	return m
}

// grantedLocked 回報這個用途是否已被核准過，且仍是同一份密文。
func (s *secretState) grantedLocked(sessionID string, spec CommandSpec) bool {
	gen, ok := s.grants[spec.grantKey(sessionID)]
	if !ok || spec.Scope == "" {
		return false
	}
	info, live := s.vault.Info(spec.SecretID)
	return live && info.Gen == gen
}

// grantLocked 記住用途，並把同一用途還在等的卡一起放行，免得使用者對同一件事再按一次。
// 回傳要一併定案的核准 id，由呼叫端在放開鎖之後處理。
func (s *secretState) grantLocked(a *commandApproval) []string {
	for key, gen := range s.grants { // 順手清掉已失效密文的紀錄
		if !slices.ContainsFunc(s.vault.List(), func(i vault.Info) bool { return i.Gen == gen }) {
			delete(s.grants, key)
		}
	}
	key := a.spec.grantKey(a.sessionID)
	s.grants[key] = a.gen
	var same []string
	for id, o := range s.approvals {
		if o != a && o.state == "pending" && o.gen == a.gen && o.spec.grantKey(o.sessionID) == key {
			same = append(same, id)
		}
	}
	return same
}

// ApprovalResult 的 Status：approved（放行這一次）、approval_pending、denied，或 busy（待決定的核准已達上限）。
type ApprovalResult struct {
	Status     string
	ApprovalID string
}

// CommandApproval 查這個指令有沒有現成的結果，不會建卡。用途已核准過的直接放行。
// 帶 approvalID 且與該指令相符、已核准：放行並用盡。待決定：回同一個 pending。已拒絕或逾時：回 denied（回報一次）。
// ok 為假代表沒有（沒帶、指令改變、核准已用盡或已清除）。
func CommandApproval(sessionID string, spec CommandSpec, approvalID string) (res ApprovalResult, ok bool) {
	secrets.mu.Lock()
	defer secrets.mu.Unlock()
	res = secrets.approvalLocked(sessionID, spec, approvalID)
	return res, res.Status != ""
}

func (s *secretState) approvalLocked(sessionID string, spec CommandSpec, approvalID string) ApprovalResult {
	d := spec.digest()
	if s.grantedLocked(sessionID, spec) {
		if a := s.approvals[approvalID]; a != nil && a.sessionID == sessionID && a.state == "approved" {
			s.dropApprovalLocked(a) // 用掉了，收尾後不必再喚醒 agent
		}
		return ApprovalResult{Status: "approved", ApprovalID: approvalID}
	}
	if a := s.approvals[approvalID]; a != nil && approvalID != "" && a.sessionID == sessionID && a.digest == d {
		switch a.state {
		case "approved":
			s.dropApprovalLocked(a)
			return ApprovalResult{Status: "approved", ApprovalID: a.id}
		case "denied":
			s.dropApprovalLocked(a)
			return ApprovalResult{Status: "denied", ApprovalID: a.id}
		default:
			return ApprovalResult{Status: "approval_pending", ApprovalID: a.id}
		}
	}
	for _, a := range s.approvals {
		if a.state == "pending" && a.sessionID == sessionID && a.digest == d {
			return ApprovalResult{Status: "approval_pending", ApprovalID: a.id}
		}
	}
	return ApprovalResult{}
}

// RequestCommandApproval 沒有現成結果時建立新核准並顯示卡片，永不阻塞；相同指令已有待決定的就沿用，不重複建卡。
func RequestCommandApproval(sessionID string, spec CommandSpec, approvalID string) ApprovalResult {
	s := secrets
	s.mu.Lock()
	if res := s.approvalLocked(sessionID, spec, approvalID); res.Status != "" {
		s.mu.Unlock()
		return res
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
	a := &commandApproval{id: newPromptID(), sessionID: sessionID, digest: spec.digest(), spec: spec, state: "pending",
		expires: time.Now().Add(approvalTimeout)}
	if info, ok := s.vault.Info(spec.SecretID); ok && spec.Scope != "" && info.MaxUses != 1 {
		a.gen = info.Gen // 只能用一次的密文用完就沒了，記住也沒有意義
	}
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
// remember 為真時連同用途一起核准；卡片沒有提供這個選項時只核准這一次。
func DecideCommandApproval(sessionID, approvalID string, allow, remember bool) error {
	s := secrets
	s.mu.Lock()
	a := s.approvals[approvalID]
	ok := a != nil && a.sessionID == sessionID && a.state == "pending"
	var same []string
	if ok && allow && remember && a.gen != 0 {
		same = s.grantLocked(a)
	}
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
	if info, live := s.vault.Info(a.spec.SecretID); live {
		s.mu.Lock()
		s.refused[info.Gen] = !allow
		s.mu.Unlock()
	}
	for _, id := range same {
		s.settle(id, "approved")
	}
	return nil
}

// SecretRefused 回報使用者最近一次是不是拒絕了用這份密文的指令。拒絕過就不再讓審查代為放行，免得 AI 換個寫法繞過去。
func SecretRefused(secretID string) bool {
	info, live := secrets.vault.Info(secretID)
	secrets.mu.Lock()
	defer secrets.mu.Unlock()
	return live && secrets.refused[info.Gen]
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
