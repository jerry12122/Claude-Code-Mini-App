package quota

import (
	"context"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// Fetcher 依 provider 擷取帳戶 quota（各實作自行決定 CLI / API）。
// account 是要查的 agent 帳號；nil 代表伺服器自己的環境。不支援多帳號的 provider 忽略它。
type Fetcher interface {
	Provider() string
	Fetch(ctx context.Context, account *agent.Account) (Snapshot, error)
}
