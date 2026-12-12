package vault

// blockSize 是 CryptProtectMemory 要求的區塊大小；所有平台共用同一個補齊長度，讓實作單一。
const blockSize = 16

// guard 是各平台的記憶體保護。每個動作都是盡力而為：失敗只回報錯誤，不影響存取與清零。
type guard struct {
	lock   func(b []byte) error // 釘住記憶體，避免換出到 swap
	seal   func(b []byte) error // 原地加密（常駐時不是明文）
	open   func(b []byte) error // 原地解密，用完要再 seal
	unlock func(b []byte)
}

// LockMemory 盡力把 b 所在的記憶體頁釘住避免換出，回傳解除函式；失敗時回傳的函式什麼都不做。
// 給 vault 以外、需要短暫保管的金鑰用（例如每個提示的一次性私鑰）。
func LockMemory(b []byte) (release func()) {
	g := platformGuard()
	if len(b) == 0 || g.lock(b) != nil {
		return func() {}
	}
	return func() { g.unlock(b) }
}
