package agent

import "context"

// Reviewer 由能做一次性審查的 runner 實作：不給工具、不讀使用者設定、不接續也不留下會話。
type Reviewer interface {
	Review(ctx context.Context, account *Account, system, data string) (string, error)
}

// PermissionReview 是獨立審查看過之後給使用者的說明，跟著授權請求一起送到畫面。
type PermissionReview struct {
	Summary string `json:"summary,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// TurnDirs 非空時，使用者可以選「這一輪刪這些資料夾裡的東西都不再問」。
	TurnDirs []string `json:"turn_dirs,omitempty"`
	// Turn 是使用者選了上面那個選項；只在伺服器內部傳遞。
	Turn bool `json:"-"`
}
