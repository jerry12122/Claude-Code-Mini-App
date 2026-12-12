// Package vault 是只存在記憶體的限時密文庫：沒有任何落盤路徑，到期、用完或撤銷即清零。
// 它不知道 session、資料庫或傳輸；上層（ws / mcp）決定誰能放、誰能用。
package vault

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

const (
	// MaxSecretBytes 是單一密文長度上限（16 KiB）。
	MaxSecretBytes = 16 * 1024
	// MaxTTLSeconds 是存活時間上限（24 小時）。
	MaxTTLSeconds = 24 * 60 * 60
)

var (
	ErrNotFound = errors.New("secret not found")
	ErrBadTTL   = errors.New("ttl_seconds must be a positive integer within 24 hours")
	ErrBadValue = errors.New("secret must be non-empty and at most 16 KiB")
)

// Info 是密文的唯讀描述；刻意不含值、雜湊、前綴與長度。
type Info struct {
	ID               string `json:"secret_id"`
	Description      string `json:"description"`
	TTLSeconds       int    `json:"ttl_seconds"`
	RemainingSeconds int    `json:"remaining_seconds"`
	UseCount         int    `json:"use_count"`
	MaxUses          int    `json:"max_uses"` // 0 表示不限次數
}

type entry struct {
	desc    string
	buf     []byte // 長度補齊到 blockSize 的倍數（CryptProtectMemory 的要求），前 n 位元組為密文
	n       int
	ttl     int
	expires time.Time
	uses    int
	maxUses int
}

// Vault 是密文庫。零值不可用，請用 New。
type Vault struct {
	mu    sync.Mutex
	items map[string]*entry
	now   func() time.Time
	g     guard
}

// New 建立空的密文庫。到期的項目即使沒人呼叫 Run 也會被所有讀取路徑視為不存在。
func New() *Vault {
	return &Vault{items: map[string]*entry{}, now: time.Now, g: platformGuard()}
}

// Run 週期性清零過期項目，直到 ctx 結束。
func (v *Vault) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			v.Sweep()
		}
	}
}

func validTTL(ttl int) bool { return ttl > 0 && ttl <= MaxTTLSeconds }

// Put 存入密文；value 會被複製，呼叫端自行清零自己的切片。maxUses 為 0 表示不限次數。
// 同 id 已存在時取代並清零舊值。
func (v *Vault) Put(id, description string, value []byte, ttlSeconds, maxUses int) error {
	if !validTTL(ttlSeconds) {
		return ErrBadTTL
	}
	if len(value) == 0 || len(value) > MaxSecretBytes {
		return ErrBadValue
	}
	if maxUses < 0 {
		maxUses = 0
	}
	buf := make([]byte, (len(value)+blockSize-1)/blockSize*blockSize)
	copy(buf, value)
	e := &entry{desc: description, buf: buf, n: len(value), ttl: ttlSeconds, maxUses: maxUses}
	// 保護盡力而為：失敗只代表記憶體沒被鎖住或加密，仍是可清零的 []byte。
	_ = v.g.lock(buf)
	_ = v.g.seal(buf)

	v.mu.Lock()
	defer v.mu.Unlock()
	if old, ok := v.items[id]; ok {
		v.wipeLocked(old)
	}
	e.expires = v.now().Add(time.Duration(ttlSeconds) * time.Second)
	v.items[id] = e
	return nil
}

// live 回傳未過期的項目；過期的當場清零並移除（呼叫端須持有鎖）。
func (v *Vault) live(id string) *entry {
	e, ok := v.items[id]
	if !ok {
		return nil
	}
	if !v.now().Before(e.expires) {
		v.wipeLocked(e)
		delete(v.items, id)
		return nil
	}
	return e
}

func (v *Vault) wipeLocked(e *entry) {
	clear(e.buf)
	v.g.unlock(e.buf)
	e.n = 0
}

// plainLocked 回傳密文明文的副本；呼叫端用完要自己清零。
func (v *Vault) plainLocked(e *entry) []byte {
	_ = v.g.open(e.buf)
	out := make([]byte, e.n)
	copy(out, e.buf[:e.n])
	_ = v.g.seal(e.buf)
	return out
}

// Use 計一次使用並把密文副本交給 fn，fn 返回後副本清零。
// 達到 maxUses 時在 fn 執行前就移除並清零庫內的那份，所以第二個呼叫者必定 not found。
func (v *Vault) Use(id string, fn func(secret []byte) error) error {
	v.mu.Lock()
	e := v.live(id)
	if e == nil {
		v.mu.Unlock()
		return ErrNotFound
	}
	e.uses++
	cp := v.plainLocked(e)
	if e.maxUses > 0 && e.uses >= e.maxUses {
		v.wipeLocked(e)
		delete(v.items, id)
	}
	v.mu.Unlock()

	defer clear(cp)
	return fn(cp)
}

// Reset 把存活時間重設為 ttlSeconds（從現在起算）。
func (v *Vault) Reset(id string, ttlSeconds int) error {
	if !validTTL(ttlSeconds) {
		return ErrBadTTL
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	e := v.live(id)
	if e == nil {
		return ErrNotFound
	}
	e.ttl = ttlSeconds
	e.expires = v.now().Add(time.Duration(ttlSeconds) * time.Second)
	return nil
}

func (v *Vault) infoLocked(id string, e *entry) Info {
	rem := int(e.expires.Sub(v.now()).Round(time.Second) / time.Second)
	if rem < 0 {
		rem = 0
	}
	return Info{ID: id, Description: e.desc, TTLSeconds: e.ttl, RemainingSeconds: rem, UseCount: e.uses, MaxUses: e.maxUses}
}

// Info 回傳單筆描述；不存在或已過期回 false。
func (v *Vault) Info(id string) (Info, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	e := v.live(id)
	if e == nil {
		return Info{}, false
	}
	return v.infoLocked(id, e), true
}

// List 回傳所有未過期項目的描述，依 id 排序。
func (v *Vault) List() []Info {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]Info, 0, len(v.items))
	for id := range v.items {
		if e := v.live(id); e != nil {
			out = append(out, v.infoLocked(id, e))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Revoke 立即清零並移除單筆；不存在回 false。
func (v *Vault) Revoke(id string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	e := v.live(id)
	if e == nil {
		return false
	}
	v.wipeLocked(e)
	delete(v.items, id)
	return true
}

// RevokeAll 清零並移除全部，回傳筆數（不計已過期的）。
func (v *Vault) RevokeAll() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := 0
	for id, e := range v.items {
		if v.now().Before(e.expires) {
			n++
		}
		v.wipeLocked(e)
		delete(v.items, id)
	}
	return n
}

// Sweep 清零並移除所有過期項目。
func (v *Vault) Sweep() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for id := range v.items {
		v.live(id)
	}
}

// Redact 遮罩 text 中庫內所有未過期密文，以及 extra（例如剛用完即焚的單次密文）。
func (v *Vault) Redact(text string, extra ...[]byte) string {
	all := v.allSecrets(extra)
	defer clearOwned(all, len(extra))
	return Redact(text, all...)
}

// RedactCut 是 Redact 加上截斷，見套件層的同名函式。
func (v *Vault) RedactCut(text string, max int, alreadyCut bool, extra ...[]byte) (string, bool) {
	all := v.allSecrets(extra)
	defer clearOwned(all, len(extra))
	return RedactCut(text, max, alreadyCut, all...)
}

// clearOwned 清零 allSecrets 自己複製出來的那段（extra 之後的部分屬於呼叫端）。
func clearOwned(all [][]byte, skip int) {
	for _, b := range all[skip:] {
		clear(b)
	}
}

func (v *Vault) allSecrets(extra [][]byte) [][]byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	all := append([][]byte(nil), extra...)
	for id := range v.items {
		if e := v.live(id); e != nil {
			all = append(all, v.plainLocked(e))
		}
	}
	return all
}
