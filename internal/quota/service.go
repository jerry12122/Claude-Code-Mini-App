package quota

import (
	"context"

	"sync"
	"time"

	"fmt"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"log/slog"
)

const ManualCooldown = 60 * time.Second

var defaultTTL = map[string]time.Duration{
	agent.TypeClaude: 5 * time.Minute,
	agent.TypeCursor: 3 * time.Minute,
	agent.TypeKiro:   5 * time.Minute,
	agent.TypeCodex:  5 * time.Minute,
}

type cacheEntry struct {
	snap      Snapshot
	fetchedAt time.Time
}

type inflightCall struct {
	done chan struct{}
	snap Snapshot
	err  error
}

// Service 是 global per-provider quota 快取（帳戶級，非 session 級）。
type Service struct {
	// resolveAccount 把「provider:帳號」的帳號名稱解析成要套用的環境；nil 時只能查伺服器自己的帳號。
	resolveAccount func(provider, name string) (*agent.Account, error)

	mu         sync.RWMutex
	cache      map[string]*cacheEntry
	lastManual map[string]time.Time
	fetchers   map[string]Fetcher
	inflight   map[string]*inflightCall
}

func NewService() *Service {
	fetchers := map[string]Fetcher{
		agent.TypeClaude:      &ClaudeFetcher{},
		agent.TypeCursor:      &CursorFetcher{},
		agent.TypeKiro:        &KiroFetcher{},
		agent.TypeCodex:       &CodexFetcher{},
		agent.TypeAntigravity: &AntigravityFetcher{},
	}
	return &Service{
		cache:      make(map[string]*cacheEntry),
		lastManual: make(map[string]time.Time),
		fetchers:   fetchers,
		inflight:   make(map[string]*inflightCall),
	}
}

// SetAccountResolver 設定帳號解析；server 啟動時呼叫。
func (s *Service) SetAccountResolver(resolve func(provider, name string) (*agent.Account, error)) {
	s.mu.Lock()
	s.resolveAccount = resolve
	s.mu.Unlock()
}

func (s *Service) ttl(key string) time.Duration {
	provider, _ := SplitKey(key)
	if d, ok := defaultTTL[provider]; ok {
		return d
	}
	return 5 * time.Minute
}

func normalizeProvider(p string) string {
	if p == "" {
		return agent.TypeClaude
	}
	if p == agent.TypeGemini {
		return agent.TypeAntigravity
	}
	if p == agent.TypeKiroACP {
		return agent.TypeKiro // 同一 kiro-cli 帳號，共用快取、進行中的刷新與冷卻。
	}
	return p
}

// Get 回傳 cache 快照（不觸發 fetch）。key 是 provider 或 Key(provider, 帳號)。
func (s *Service) Get(key string) Snapshot {
	key = normalizeKey(key)
	provider, account := SplitKey(key)
	s.mu.RLock()
	ent, ok := s.cache[key]
	_, fetching := s.inflight[key]
	s.mu.RUnlock()
	if !ok {
		return Snapshot{Provider: provider, Account: account, DisplayText: "—", Fetching: fetching}
	}
	snap := ent.snap
	snap.Provider, snap.Account = provider, account
	snap.Fetching = snap.Fetching || fetching
	snap.Stale = snap.Stale || time.Since(ent.fetchedAt) > s.ttl(key)*2
	if snap.UpdatedAt.IsZero() && !ent.snap.Stale {
		snap.UpdatedAt = ent.fetchedAt
	}
	return snap
}

// GetAll 回傳已知 provider 的 cache，加上已抓過的帳號（key 為「provider:帳號」）。
func (s *Service) GetAll() map[string]Snapshot {
	out := make(map[string]Snapshot)
	for _, p := range []string{agent.TypeClaude, agent.TypeCursor, agent.TypeKiro, agent.TypeKiroACP, agent.TypeCodex, agent.TypeAntigravity} {
		out[p] = s.Get(p)
	}
	s.mu.RLock()
	keys := make([]string, 0)
	for k := range s.cache {
		if _, account := SplitKey(k); account != "" {
			keys = append(keys, k)
		}
	}
	s.mu.RUnlock()
	for _, k := range keys {
		out[k] = s.Get(k)
	}
	return out
}

// Warmup 冷啟動時背景 prefetch（各 provider 一次）。
func (s *Service) Warmup(ctx context.Context) {
	for _, p := range []string{agent.TypeClaude, agent.TypeCursor, agent.TypeKiro, agent.TypeCodex, agent.TypeAntigravity} {
		provider := p
		go func() {
			if _, err := s.refresh(ctx, provider, false); err != nil {
				slog.Info(fmt.Sprintf("[quota] warmup %s: %v", provider, err))
			}
		}()
	}
}

// RefreshAfterRun agent 完成後若 cache 過期則背景更新。
func (s *Service) RefreshAfterRun(ctx context.Context, key string) (Snapshot, error) {
	key = normalizeKey(key)
	s.mu.RLock()
	ent, ok := s.cache[key]
	s.mu.RUnlock()
	if ok && time.Since(ent.fetchedAt) < s.ttl(key) {
		return s.Get(key), nil
	}
	return s.refresh(ctx, key, false)
}

// RefreshManual 手動刷新（60s cooldown，force fetch）。
func (s *Service) RefreshManual(ctx context.Context, key string) (Snapshot, error) {
	key = normalizeKey(key)
	s.mu.Lock()
	if t, ok := s.lastManual[key]; ok && time.Since(t) < ManualCooldown {
		s.mu.Unlock()
		snap := s.Get(key)
		snap.Error = "請稍後再試（60 秒冷卻）"
		return snap, nil
	}
	s.lastManual[key] = time.Now()
	s.mu.Unlock()
	return s.refresh(ctx, key, true)
}

// UseFetch 把現有 provider 的擷取換成行程內函式。隔離的臨時程序用它避開真供應商。
func (s *Service) UseFetch(fetch func(context.Context, string) (Snapshot, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.fetchers))
	for name := range s.fetchers {
		names = append(names, name)
	}
	for _, name := range names {
		provider := name
		s.fetchers[provider] = funcFetcher{provider: provider, fetch: func(ctx context.Context, account *agent.Account) (Snapshot, error) {
			return fetch(ctx, Key(provider, account.AccountName()))
		}}
	}
}

// Store 寫入快取，不向外擷取。守門讀的是這份快取。
func (s *Service) Store(key string, snap Snapshot) {
	key = normalizeKey(key)
	snap.Provider, snap.Account = SplitKey(key)
	s.mu.Lock()
	s.cache[key] = &cacheEntry{snap: snap, fetchedAt: time.Now()}
	s.mu.Unlock()
}

type funcFetcher struct {
	provider string
	fetch    func(context.Context, *agent.Account) (Snapshot, error)
}

func (f funcFetcher) Provider() string { return f.provider }

func (f funcFetcher) Fetch(ctx context.Context, account *agent.Account) (Snapshot, error) {
	return f.fetch(ctx, account)
}

func (s *Service) refresh(ctx context.Context, key string, force bool) (Snapshot, error) {
	key = normalizeKey(key)
	provider, name := SplitKey(key)
	s.mu.RLock()
	f, ok := s.fetchers[provider]
	resolve := s.resolveAccount
	s.mu.RUnlock()
	if !ok {
		return Snapshot{Provider: provider, Account: name}, nil
	}
	var account *agent.Account
	if name != "" {
		if resolve == nil {
			return Snapshot{Provider: provider, Account: name, DisplayText: "—"}, fmt.Errorf("quota: 無法解析帳號 %s", name)
		}
		acc, err := resolve(provider, name)
		if err != nil {
			return Snapshot{Provider: provider, Account: name, DisplayText: "—", Error: err.Error()}, err
		}
		account = acc
	}
	if !force {
		s.mu.RLock()
		ent, has := s.cache[key]
		s.mu.RUnlock()
		if has && time.Since(ent.fetchedAt) < s.ttl(key) {
			return s.Get(key), nil
		}
	}

	s.mu.Lock()
	if call, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		<-call.done
		if call.err != nil {
			snap := s.Get(key)
			if snap.DisplayText == "—" {
				snap.Error = call.err.Error()
			}
			return snap, call.err
		}
		return call.snap, nil
	}
	call := &inflightCall{done: make(chan struct{})}
	s.inflight[key] = call
	s.mu.Unlock()

	defer func() {
		close(call.done)
		s.mu.Lock()
		delete(s.inflight, key)
		s.mu.Unlock()
	}()

	snap, err := f.Fetch(ctx, account)
	snap.Provider, snap.Account = SplitKey(key)
	call.snap, call.err = snap, err
	if err != nil {
		slog.Info(fmt.Sprintf("[quota] fetch %s: %v", key, err))
		prev := s.Get(key)
		if prev.DisplayText != "—" {
			prev.Error = err.Error()
			prev.Fetching = false
			call.snap = prev
			return prev, err
		}
		snap.Error = err.Error()
		snap.Fetching = false
		call.snap = snap
		return snap, err
	}

	s.mu.Lock()
	s.cache[key] = &cacheEntry{snap: snap, fetchedAt: time.Now()}
	s.mu.Unlock()
	call.snap = snap
	return snap, nil
}
