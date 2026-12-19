package quota

import "strings"

// 額度快取的 key：只有 provider（伺服器自己的帳號），或「provider:帳號名稱」。
// 帳號名稱只有小寫英數、_、-，不會含冒號。

// Key 組額度快取 key；account 為空時就是 provider。
func Key(provider, account string) string {
	provider = normalizeProvider(provider)
	if account == "" {
		return provider
	}
	return provider + ":" + account
}

// SplitKey 拆出 provider 與帳號名稱。
func SplitKey(key string) (provider, account string) {
	provider, account, _ = strings.Cut(key, ":")
	return normalizeProvider(provider), account
}

func normalizeKey(key string) string {
	p, a := SplitKey(key)
	return Key(p, a)
}
