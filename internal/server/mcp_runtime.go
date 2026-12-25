package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/auth"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/config"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	mymcp "github.com/jerry12122/Claude-Code-Mini-App/internal/mcp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// mcpTokenPrefix 讓 token 一眼看得出用途，也方便祕密掃描工具辨識。
const mcpTokenPrefix = "mcp_"

// mcpTouchEvery 是同一把 token 寫入「最後使用」的最短間隔，避免每個請求都寫資料庫。
const mcpTouchEvery = time.Minute

// mcpRuntime 讓 /mcp 的開關、token 與跳數上限在執行時生效，不必重啟。
// config.yaml 的 mcp_token 仍有效：它是一把網頁唯讀的 token，而且有它時服務一律開著。
type mcpRuntime struct {
	db          *db.DB
	configToken string
	configHops  int
	// internalToken 給 MCP 連回自己 WebSocket 用，每次啟動隨機產生，只接受 loopback。
	internalToken string
	reg           *mymcp.Registry
	// notifyUser 是設定頁的預設通知對象，傳檔到 Telegram 用。
	notifyUser func() int64

	mu       sync.RWMutex
	settings db.MCPSettings
	stored   bool
	tokens   map[string]string // SHA-256 hex → token id
	touched  map[string]time.Time
}

func newMCPRuntime(database *db.DB, cfg *config.Config) (*mcpRuntime, error) {
	r := &mcpRuntime{
		db:            database,
		configToken:   cfg.McpToken,
		configHops:    cfg.McpMaxHops,
		internalToken: rand.Text(),
		touched:       map[string]time.Time{},
	}
	if err := r.reload(); err != nil {
		return nil, err
	}
	return r, nil
}

// reload 從資料庫重讀開關與 token 雜湊，並同步自動交接。
func (r *mcpRuntime) reload() error {
	s, stored, err := r.db.GetMCPSettings()
	if err != nil {
		return err
	}
	list, err := r.db.ListMCPTokens()
	if err != nil {
		return err
	}
	tokens := make(map[string]string, len(list))
	for _, t := range list {
		tokens[t.Hash] = t.ID
	}
	r.mu.Lock()
	r.settings, r.stored, r.tokens = s, stored, tokens
	r.mu.Unlock()
	r.syncHandoff()
	return nil
}

// forcedByConfig：config.yaml 設了 mcp_token，網頁不能關掉服務。
func (r *mcpRuntime) forcedByConfig() bool { return r.configToken != "" }

// enabled 回報 /mcp 目前是否開著。
func (r *mcpRuntime) enabled() bool {
	if r.forcedByConfig() {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.settings.Enabled
}

// maxHops 回傳目前的互問跳數上限：設定頁存過以它為準，否則用 config，再否則用預設。
func (r *mcpRuntime) maxHops() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.stored && r.settings.MaxHops > 0 {
		return r.settings.MaxHops
	}
	if r.configHops > 0 {
		return r.configHops
	}
	return mymcp.DefaultMaxHops
}

// current 回傳設定頁要顯示的開關與跳數。
func (r *mcpRuntime) current() db.MCPSettings {
	return db.MCPSettings{Enabled: r.enabled(), MaxHops: r.maxHops()}
}

// save 寫入設定並立即生效。
func (r *mcpRuntime) save(s db.MCPSettings) error {
	if err := r.db.PutMCPSettings(s); err != nil {
		return err
	}
	return r.reload()
}

// syncHandoff：會話失效時的自動交接要靠 MCP 讀舊會話，所以跟著開關走。
func (r *mcpRuntime) syncHandoff() {
	if r.reg == nil {
		return
	}
	if r.enabled() {
		ws.SetHandoffStarter(r.reg.SendMessage)
	} else {
		ws.SetHandoffStarter(nil)
	}
}

// authenticate 判斷這個請求是否帶著有效的 MCP 憑證；有效時記下最後使用。
// 內部 token 只接受 loopback；其他 token 只在服務開著時有效。
func (r *mcpRuntime) authenticate(c *fiber.Ctx) bool {
	header := c.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" {
		return false
	}
	if c.Context().RemoteIP().IsLoopback() && subtle.ConstantTimeCompare([]byte(token), []byte(r.internalToken)) == 1 {
		return true
	}
	if !r.enabled() {
		return false
	}
	if r.configToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(r.configToken)) == 1 {
		return true
	}
	sum := sha256.Sum256([]byte(token))
	// 先算雜湊再查表：比對的是雜湊值，不會因 token 前綴相同而洩漏時間差。
	r.mu.RLock()
	id, ok := r.tokens[hex.EncodeToString(sum[:])]
	r.mu.RUnlock()
	if ok {
		r.touch(id, auth.RealIP(c))
	}
	return ok
}

// isAgentToken 回報 token 是否為任何一種 MCP 憑證（不檢查來源，也不記錄使用）。
func (r *mcpRuntime) isAgentToken(token string) bool {
	if token == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(r.internalToken)) == 1 ||
		(r.configToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(r.configToken)) == 1) {
		return true
	}
	sum := sha256.Sum256([]byte(token))
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.tokens[hex.EncodeToString(sum[:])]
	return ok
}

func (r *mcpRuntime) touch(id, ip string) {
	now := time.Now()
	r.mu.Lock()
	last := r.touched[id]
	if now.Sub(last) < mcpTouchEvery {
		r.mu.Unlock()
		return
	}
	r.touched[id] = now
	r.mu.Unlock()
	if err := r.db.TouchMCPToken(id, now, ip); err != nil {
		slog.Warn("[mcp] 記錄 token 使用時間失敗", "id", id, "err", err)
	}
}

// createToken 產生一把新 token，回傳完整值（只此一次）與存檔資料。
func (r *mcpRuntime) createToken(name string) (string, db.MCPToken, error) {
	secret, t, err := newMCPToken(r.db, name)
	if err != nil {
		return "", db.MCPToken{}, err
	}
	if err := r.reload(); err != nil {
		return "", db.MCPToken{}, err
	}
	return secret, t, nil
}

// newMCPToken 產生一把 token 存進資料庫，回傳完整值（只此一次）與存檔資料。
// 首次設定精靈在正常模式啟動前也用它，所以不經過 mcpRuntime。
func newMCPToken(database *db.DB, name string) (string, db.MCPToken, error) {
	secret := mcpTokenPrefix + rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(secret))
	t := db.MCPToken{
		ID:        rand.Text()[:12],
		Name:      name,
		Last4:     secret[len(secret)-4:],
		Hash:      hex.EncodeToString(sum[:]),
		CreatedAt: time.Now().UTC(),
	}
	if err := database.CreateMCPToken(t); err != nil {
		return "", db.MCPToken{}, err
	}
	return secret, t, nil
}

// revokeToken 撤銷一把 token，立即失效。
func (r *mcpRuntime) revokeToken(id string) (bool, error) {
	ok, err := r.db.DeleteMCPToken(id)
	if err != nil || !ok {
		return ok, err
	}
	r.mu.Lock()
	delete(r.touched, id)
	r.mu.Unlock()
	return true, r.reload()
}

// gate 在服務關著時讓 /mcp 回 404，與沒有設定 mcp_token 時一樣。
func (r *mcpRuntime) gate(c *fiber.Ctx) error {
	if !r.enabled() {
		return fiber.ErrNotFound
	}
	return c.Next()
}
