package config

import (
	"bytes"
	"errors"
	"os"

	"go.yaml.in/yaml/v3"
)

// SavePasswordHash 與 startup 遷移共用排他鎖、原檔重核與原子替換；不修改記憶體設定。
func (cfg *Config) SavePasswordHash(expected, next string) error {
	fail := errors.New("密碼設定未儲存；請檢查權限或並行修改後重試")
	if cfg.passwordFile == "" || !passwordHashValid(expected) || !passwordHashValid(next) {
		return fail
	}
	raw, err := os.ReadFile(cfg.passwordFile)
	if err != nil {
		return fail
	}
	body, legacy, err := preparePasswordConfig(raw)
	if err != nil || legacy != nil || !bytes.Equal(raw, body) {
		return fail
	}
	var doc yaml.Node
	if yaml.Unmarshal(raw, &doc) != nil || len(doc.Content) != 1 {
		return fail
	}
	web := mappingValue(doc.Content[0], "web")
	if web == nil || web.Anchor != "" {
		return fail
	}
	hash := mappingValue(web, "password_hash")
	if hash == nil || hash.Anchor != "" || hash.Value != expected {
		return fail
	}
	hash.Value = next
	body, err = yaml.Marshal(&doc)
	if err != nil {
		return fail
	}
	if migratePasswordFile(cfg.passwordFile, raw, body, replacePasswordFile) != nil {
		return fail
	}
	return nil
}
