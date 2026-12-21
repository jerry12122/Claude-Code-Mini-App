package ws

import (
	"errors"
	"fmt"
	"sync"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
)

// agent 帳號的來源由 server 注入（config.yaml 加上設定頁存的帳號），ws 只負責查詢與套用。

var accountSource struct {
	mu   sync.RWMutex
	list func() ([]agent.AccountDef, error)
}

// ErrAccountNotFound 表示會話指定的帳號已不存在（被刪除或改名）。
var ErrAccountNotFound = errors.New("找不到這個帳號")

// SetAccountSource 設定帳號清單來源；server 啟動時呼叫一次。nil 代表沒有任何帳號。
func SetAccountSource(list func() ([]agent.AccountDef, error)) {
	accountSource.mu.Lock()
	accountSource.list = list
	accountSource.mu.Unlock()
}

// ListAccountDefs 回傳目前所有帳號定義（config.yaml 在前）。
func ListAccountDefs() ([]agent.AccountDef, error) {
	accountSource.mu.RLock()
	list := accountSource.list
	accountSource.mu.RUnlock()
	if list == nil {
		return nil, nil
	}
	return list()
}

// DefaultAccountName 回傳 agent 勾了預設的帳號名稱；沒有時為空字串（伺服器預設登入）。
func DefaultAccountName(agentType string) (string, error) {
	if !agent.SupportsAccounts(agentType) {
		return "", nil
	}
	defs, err := ListAccountDefs()
	if err != nil {
		return "", err
	}
	return agent.DefaultAccountName(defs, agentType), nil
}

// ResolveAccount 把會話的帳號名稱解析成可以套用的 Account。名稱為空時回傳 nil（伺服器自己的環境）。
// 帳號不存在時回傳 ErrAccountNotFound，不退回預設帳號，避免把對話寫進別的帳號。
func ResolveAccount(agentType, name string) (*agent.Account, error) {
	if name == "" {
		return nil, nil
	}
	if !agent.SupportsAccounts(agentType) {
		return nil, agent.ErrAccountsUnsupported
	}
	defs, err := ListAccountDefs()
	if err != nil {
		return nil, err
	}
	def, ok := agent.FindAccountDef(defs, agentType, name)
	if !ok {
		return nil, fmt.Errorf("%w：%s。請到會話的「切換啟動設定」改用其他帳號", ErrAccountNotFound, name)
	}
	return def.Resolve("")
}

// normalizeSessionAccount 決定新會話的帳號：沒指定時用預設帳號（沒勾預設就是伺服器預設登入）；
// ServerAccountName 明確指定伺服器預設登入；其他名稱必須存在。
func normalizeSessionAccount(agentType, name string) (string, error) {
	if name == agent.ServerAccountName {
		return "", nil
	}
	if name == "" {
		return DefaultAccountName(agentType)
	}
	if _, err := ResolveAccount(agentType, name); err != nil {
		return "", err
	}
	return name, nil
}

// QuotaKey 回傳會話的額度快取 key。帳號沒改任何環境（例如沒寫 env 的 personal）時
// 跟伺服器自己的帳號共用 provider key，避免同一個登入抓兩份額度。
func QuotaKey(agentType, profile string) string {
	acc, err := ResolveAccount(agentType, profile)
	if err != nil || acc == nil || (len(acc.Set) == 0 && len(acc.Unset) == 0) {
		return quota.Key(agentType, "")
	}
	return quota.Key(agentType, acc.Name)
}

// quotaKey 以資料庫裡會話目前的帳號算額度 key；帳號可能在連線期間被切換，所以每次重讀。
func (h *wsConn) quotaKey() string {
	s, err := h.database.GetSession(h.sessionID)
	if err != nil {
		return quota.Key(h.agentType, "")
	}
	return QuotaKey(h.agentType, s.AgentProfile)
}

// QuotaAccountResolver 給 quota.Service 用：依 provider 與帳號名稱解析環境。
func QuotaAccountResolver(provider, name string) (*agent.Account, error) {
	return ResolveAccount(provider, name)
}
