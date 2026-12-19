package auth

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// sessionEntry 單一 Web session 的過期時間與對應的 Telegram 使用者（供通知用）。
type sessionEntry struct {
	exp     time.Time
	tgID    int64
	revoked chan struct{}
	// App 鎖定：locked 時擁有者 API 回 423；lockCh 在上鎖時關閉，讓 WebSocket 斷線，解鎖時換新的。
	locked     bool
	lockCh     chan struct{}
	lastActive time.Time // 最後一次「人的操作」（由前端回報），閒置鎖定以此計算
}

// Store 是記憶體內的 session token 儲存區。
type Store struct {
	mu       sync.Mutex
	sessions map[string]sessionEntry
	ttl      time.Duration
	// unlockedAt 記每個 Telegram 使用者最後一次解鎖的時間：Mini App 關掉重開會換新 token，
	// 在寬限期內重開才不必再解鎖。
	unlockedAt map[int64]time.Time
	now        func() time.Time // 測試可替換
}

func NewStore(ttl time.Duration) *Store {
	s := &Store{
		sessions:   make(map[string]sessionEntry),
		ttl:        ttl,
		unlockedAt: make(map[int64]time.Time),
		now:        time.Now,
	}
	go s.cleanup()
	return s
}

// SetTTL 改變之後登入與延長時使用的有效期；已發出的 token 到下次延長才套用。
func (s *Store) SetTTL(ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	s.mu.Lock()
	s.ttl = ttl
	s.mu.Unlock()
}

// Create 產生一個新的 session token。tgID 為登入時綁定的 Telegram 使用者（白名單內），0 表示未綁定（不發 TG 通知）。
func (s *Store) Create(tgID int64) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	now := s.now()
	s.sessions[token] = sessionEntry{exp: now.Add(s.ttl), tgID: tgID, revoked: make(chan struct{}), lockCh: make(chan struct{}), lastActive: now}
	s.mu.Unlock()
	return token, nil
}

// Validate 檢查 token 是否有效且未過期，並回傳綁定的 tg_id（可能為 0）。
func (s *Store) Validate(token string) (valid bool, tgID int64) {
	if token == "" {
		return false, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok {
		return false, 0
	}
	if time.Now().After(ent.exp) {
		if ent := s.sessions[token]; ent.revoked != nil {
			close(ent.revoked)
		}
		delete(s.sessions, token)
		return false, 0
	}
	return true, ent.tgID
}

// Refresh extends a live session's idle deadline, never reviving an expired token.
func (s *Store) Refresh(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok || !ent.exp.After(time.Now()) {
		return false
	}
	ent.exp = time.Now().Add(s.ttl)
	s.sessions[token] = ent
	return true
}

// Lifetime returns the expiry and revocation signal for a currently valid login.
func (s *Store) Lifetime(token string) (time.Time, <-chan struct{}, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok || !ent.exp.After(time.Now()) {
		return time.Time{}, nil, false
	}
	return ent.exp, ent.revoked, true
}

// Delete 登出時移除 token。
func (s *Store) Delete(token string) {
	s.mu.Lock()
	if ent := s.sessions[token]; ent.revoked != nil {
		close(ent.revoked)
	}
	delete(s.sessions, token)
	s.mu.Unlock()
}

// DeleteAll 撤銷此 store 的全部憑證，並通知既有 WebSocket；其他 store 不受影響。
func (s *Store) DeleteAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, ent := range s.sessions {
		close(ent.revoked)
		delete(s.sessions, token)
	}
}

// cleanup 每小時清除過期的 session。
func (s *Store) cleanup() {
	ticker := time.NewTicker(time.Hour)
	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		for token, ent := range s.sessions {
			if now.After(ent.exp) {
				if ent := s.sessions[token]; ent.revoked != nil {
					close(ent.revoked)
				}
				delete(s.sessions, token)
			}
		}
		s.mu.Unlock()
	}
}

// LockState 是單一登入的鎖定狀態快照。
type LockState struct {
	Locked     bool
	LastActive time.Time
	TgID       int64
	LockCh     <-chan struct{} // 上鎖時關閉
}

// State 回傳登入的鎖定狀態；token 不存在或已過期回 ok=false。
func (s *Store) State(token string) (LockState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok || !ent.exp.After(s.now()) {
		return LockState{}, false
	}
	return LockState{Locked: ent.locked, LastActive: ent.lastActive, TgID: ent.tgID, LockCh: ent.lockCh}, true
}

// Lock 鎖住單一登入並通知其 WebSocket；已鎖住或不存在回 false。
func (s *Store) Lock(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lockLocked(token)
}

func (s *Store) lockLocked(token string) bool {
	ent, ok := s.sessions[token]
	if !ok || ent.locked {
		return false
	}
	ent.locked = true
	if ent.lockCh != nil {
		close(ent.lockCh)
	}
	s.sessions[token] = ent
	return true
}

// LockAll 鎖住此 store 的全部登入，並清掉解鎖寬限期。
func (s *Store) LockAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token := range s.sessions {
		s.lockLocked(token)
	}
	clear(s.unlockedAt)
}

// LockIfIdle 在最後操作超過 idle 時鎖住登入；回傳目前是否為鎖住狀態。idle <= 0 不做閒置判斷。
func (s *Store) LockIfIdle(token string, idle time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok {
		return false
	}
	if !ent.locked && idle > 0 && s.now().Sub(ent.lastActive) > idle {
		s.lockLocked(token)
		return true
	}
	return ent.locked
}

// Unlock 解鎖單一登入、重設閒置計時，並記下該 Telegram 使用者的解鎖時間。
func (s *Store) Unlock(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok || !ent.exp.After(s.now()) {
		return false
	}
	now := s.now()
	if ent.locked {
		ent.locked = false
		ent.lockCh = make(chan struct{})
	}
	ent.lastActive = now
	s.sessions[token] = ent
	if ent.tgID != 0 {
		s.unlockedAt[ent.tgID] = now
	}
	return true
}

// Touch 記錄一次人的操作；鎖住時不做事（解鎖只能走 Unlock）。
func (s *Store) Touch(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ent, ok := s.sessions[token]
	if !ok || ent.locked || !ent.exp.After(s.now()) {
		return false
	}
	ent.lastActive = s.now()
	s.sessions[token] = ent
	if ent.tgID != 0 {
		if _, seen := s.unlockedAt[ent.tgID]; seen {
			s.unlockedAt[ent.tgID] = ent.lastActive
		}
	}
	return true
}

// RecentlyUnlocked 回答這個 Telegram 使用者是否在 window 內解鎖或操作過（重開 Mini App 的寬限期）。
func (s *Store) RecentlyUnlocked(tgID int64, window time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.unlockedAt[tgID]
	return ok && s.now().Sub(at) <= window
}

// ResetIdle 把所有未鎖住登入的閒置計時從現在重新起算（剛開啟鎖定時用，避免立刻被鎖）。
func (s *Store) ResetIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for token, ent := range s.sessions {
		if !ent.locked {
			ent.lastActive = now
			s.sessions[token] = ent
		}
	}
}
