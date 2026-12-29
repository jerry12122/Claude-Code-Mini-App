// 臨時密文傳輸：提示註冊表。密文只走「使用者輸入 → NaCl box 加密 → server 記憶體」，
// 不進資料庫、日誌或一般聊天路徑。這個檔只管提示與加解密；誰能收到訊息由 wsConn.send 過濾。

package ws

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/nacl/box"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/vault"
)

// 設計取值：未經量測，改動需同步 docs/spectra 的 spec。
var (
	secretPromptTimeout = 180 * time.Second // var：測試縮短用
	secretResultKeep    = 10 * time.Minute  // 終態沒人輪詢時的保留時間
)

const (
	maxSecretIDLen    = 128
	maxPendingPrompts = 8 // 同時待處理的提示（與待核准的指令）上限，避免 agent 用不同 id 狂建卡片
)

var (
	errUnknownPrompt = errors.New("提示不存在、已逾時或已處理")
	errSecretDecrypt = errors.New("密文無法解密")
	errBadSubmission = errors.New("提交格式錯誤")
)

// secretPromptMsg 是 secret_prompt／secret_prompt_done 的內容；絕不含密文或其傳輸內容。
type secretPromptMsg struct {
	PromptID           string `json:"prompt_id"`
	SecretID           string `json:"secret_id"`
	Description        string `json:"description,omitempty"`
	RequesterSessionID string `json:"requester_session_id,omitempty"`
	ServerPublicKey    string `json:"server_public_key,omitempty"`
	DefaultTTLSeconds  int    `json:"default_ttl_seconds,omitempty"`
	ExpiresAt          int64  `json:"expires_at,omitempty"` // Unix 毫秒
	Status             string `json:"status,omitempty"`     // 只有 done 帶：stored／cancelled／expired
}

// secretSubmission 是前端 secret_submit 的欄位（皆為 base64，除了 ttl 與 single_use）。
type secretSubmission struct {
	ClientPublicKey string
	Nonce           string
	Ciphertext      string
	TTLSeconds      int
	SingleUse       bool
}

// SecretRequestResult 是 request_secret 的結果。
type SecretRequestResult struct {
	Status           string `json:"status"` // stored | pending | cancelled | expired
	SecretID         string `json:"secret_id"`
	PromptID         string `json:"prompt_id,omitempty"`
	RemainingSeconds int    `json:"remaining_seconds,omitempty"`
}

type secretPrompt struct {
	id, secretID, sessionID, requester, desc string
	defaultTTL                               int
	pub                                      [32]byte
	priv                                     *[32]byte
	unlock                                   func() // 釋放私鑰所在記憶體頁的鎖
	expires                                  time.Time
	timer                                    *time.Timer
}

func (p *secretPrompt) msg() *secretPromptMsg {
	return &secretPromptMsg{
		PromptID: p.id, SecretID: p.secretID, Description: p.desc, RequesterSessionID: p.requester,
		ServerPublicKey:   base64.StdEncoding.EncodeToString(p.pub[:]),
		DefaultTTLSeconds: p.defaultTTL, ExpiresAt: p.expires.UnixMilli(),
	}
}

// discard 清零私鑰並停止逾時計時器（呼叫端須持有鎖）。
func (p *secretPrompt) discard() {
	*p.priv = [32]byte{}
	p.unlock()
	p.timer.Stop()
}

type secretState struct {
	mu        sync.Mutex
	vault     *vault.Vault
	prompts   map[string]*secretPrompt    // prompt_id → 待處理提示
	bySecret  map[string]*secretPrompt    // secret_id → 待處理提示（同一 id 最多一個）
	results   map[string]string           // secret_id → 尚未回報的終態（cancelled／expired）
	approvals map[string]*commandApproval // approval_id → 指令核准（secret_approval.go）
	grants    map[string]uint64           // 已核准的用途 → 密文的 Gen
	refused   map[uint64]bool             // 密文的 Gen → 使用者最近一次是不是拒絕
	notify    func(sessionID string, m serverMsg)
}

func newSecretState() *secretState {
	return &secretState{
		vault:     vault.New(),
		prompts:   map[string]*secretPrompt{},
		bySecret:  map[string]*secretPrompt{},
		results:   map[string]string{},
		approvals: map[string]*commandApproval{},
		grants:    map[string]uint64{},
		refused:   map[uint64]bool{},
		notify:    func(sessionID string, m serverMsg) { hub.Broadcast(sessionID, m) },
	}
}

var secrets = newSecretState()

// SecretVault 回傳全 server 共用的密文庫（不分 session）。
func SecretVault() *vault.Vault { return secrets.vault }

func newPromptID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// RequestSecret 要求使用者提供密文，永不阻塞：已有有效密文回 stored；已有待處理提示回 pending 而不重建；
// 有尚未回報的終態就回報一次（下一次呼叫才建立新提示）；否則建立提示並請該 session 的擁有者連線顯示輸入卡。
// sessionID 是顯示卡片的 session；requesterSessionID 是請求者自報的 session，只作為卡片上的辨識資訊。
func RequestSecret(sessionID, requesterSessionID, secretID, description string, defaultTTL int) (SecretRequestResult, error) {
	secretID = strings.TrimSpace(secretID)
	if secretID == "" || len(secretID) > maxSecretIDLen {
		return SecretRequestResult{}, fmt.Errorf("secret_id 必須是 1 到 %d 個字元", maxSecretIDLen)
	}
	if defaultTTL != 0 && (defaultTTL < 0 || defaultTTL > vault.MaxTTLSeconds) {
		return SecretRequestResult{}, vault.ErrBadTTL
	}
	s := secrets
	s.mu.Lock()
	if info, ok := s.vault.Info(secretID); ok {
		s.mu.Unlock()
		return SecretRequestResult{Status: "stored", SecretID: secretID, RemainingSeconds: info.RemainingSeconds}, nil
	}
	if p := s.bySecret[secretID]; p != nil {
		s.mu.Unlock()
		return SecretRequestResult{Status: "pending", SecretID: secretID, PromptID: p.id}, nil
	}
	if st, ok := s.results[secretID]; ok {
		delete(s.results, secretID)
		s.mu.Unlock()
		return SecretRequestResult{Status: st, SecretID: secretID}, nil
	}
	if len(s.prompts) >= maxPendingPrompts {
		s.mu.Unlock()
		return SecretRequestResult{}, fmt.Errorf("待處理的密文提示過多（上限 %d），請先處理或取消", maxPendingPrompts)
	}
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		s.mu.Unlock()
		return SecretRequestResult{}, fmt.Errorf("產生金鑰失敗: %w", err)
	}
	p := &secretPrompt{
		id: newPromptID(), secretID: secretID, sessionID: sessionID, requester: requesterSessionID,
		desc: description, defaultTTL: defaultTTL, pub: *pub, priv: priv, unlock: vault.LockMemory(priv[:]),
		expires: time.Now().Add(secretPromptTimeout),
	}
	p.timer = time.AfterFunc(secretPromptTimeout, func() { s.finish(p.id, "expired") })
	s.prompts[p.id], s.bySecret[secretID] = p, p
	s.mu.Unlock()

	s.notify(sessionID, serverMsg{Type: "secret_prompt", SecretPrompt: p.msg()})
	return SecretRequestResult{Status: "pending", SecretID: secretID, PromptID: p.id}, nil
}

// finish 以 cancelled／expired 結束提示：丟棄私鑰、記下終態、通知畫面關卡。
func (s *secretState) finish(promptID, status string) {
	s.mu.Lock()
	p := s.prompts[promptID]
	if p == nil {
		s.mu.Unlock()
		return
	}
	s.dropLocked(p)
	s.results[p.secretID] = status
	id := p.secretID
	time.AfterFunc(secretResultKeep, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.results[id] == status && s.bySecret[id] == nil {
			delete(s.results, id)
		}
	})
	s.mu.Unlock()
	s.notify(p.sessionID, serverMsg{Type: "secret_prompt_done", SecretPrompt: &secretPromptMsg{PromptID: p.id, SecretID: p.secretID, Status: status}})
}

func (s *secretState) dropLocked(p *secretPrompt) {
	p.discard()
	delete(s.prompts, p.id)
	delete(s.bySecret, p.secretID)
}

// promptSecretID 回傳待處理提示的 secret_id（找不到或不屬於該 session 回空字串），只用來組喚醒訊息。
func promptSecretID(sessionID, promptID string) string {
	s := secrets
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.prompts[promptID]; p != nil && p.sessionID == sessionID {
		return p.secretID
	}
	return ""
}

// SubmitSecret 解密並存入密文庫。解密或存放失敗時回錯誤且提示維持待處理；成功才丟棄私鑰。
// sessionID 必須是提示所屬的 session（呼叫端另外確認這條連線是擁有者連線）。
func SubmitSecret(sessionID, promptID string, sub secretSubmission) error {
	s := secrets
	s.mu.Lock()
	p := s.prompts[promptID]
	if p == nil || p.sessionID != sessionID {
		s.mu.Unlock()
		return errUnknownPrompt
	}
	plain, err := openSecret(p, sub)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	defer clear(plain)
	maxUses := 0
	if sub.SingleUse {
		maxUses = 1
	}
	if err := s.vault.Put(p.secretID, p.desc, plain, sub.TTLSeconds, maxUses); err != nil {
		s.mu.Unlock()
		return err
	}
	s.dropLocked(p)
	s.mu.Unlock()
	s.notify(p.sessionID, serverMsg{Type: "secret_prompt_done", SecretPrompt: &secretPromptMsg{PromptID: p.id, SecretID: p.secretID, Status: "stored"}})
	return nil
}

func openSecret(p *secretPrompt, sub secretSubmission) ([]byte, error) {
	var clientPub [32]byte
	var nonce [24]byte
	cp, e1 := base64.StdEncoding.DecodeString(sub.ClientPublicKey)
	nb, e2 := base64.StdEncoding.DecodeString(sub.Nonce)
	ct, e3 := base64.StdEncoding.DecodeString(sub.Ciphertext)
	if e1 != nil || e2 != nil || e3 != nil || len(cp) != 32 || len(nb) != 24 || len(ct) == 0 {
		return nil, errBadSubmission
	}
	copy(clientPub[:], cp)
	copy(nonce[:], nb)
	plain, ok := box.Open(nil, ct, &nonce, &clientPub, p.priv)
	if !ok {
		return nil, errSecretDecrypt
	}
	return plain, nil
}

// CancelSecretPrompt 取消待處理的提示（使用者按取消）。
func CancelSecretPrompt(sessionID, promptID string) error {
	s := secrets
	s.mu.Lock()
	p := s.prompts[promptID]
	owned := p != nil && p.sessionID == sessionID
	s.mu.Unlock()
	if !owned {
		return errUnknownPrompt
	}
	s.finish(promptID, "cancelled")
	return nil
}

// PendingSecretPrompts 回傳該 session 仍待處理的提示，供連線重連或載入 session 時補送卡片。
func PendingSecretPrompts(sessionID string) []secretPromptMsg {
	s := secrets
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []secretPromptMsg
	for _, p := range s.prompts {
		if p.sessionID == sessionID {
			out = append(out, *p.msg())
		}
	}
	return out
}
