package config

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/bcrypt"
)

// PasswordValid 只檢查政策，驗證與 hash 仍使用原始 bytes。
func PasswordValid(pw string) error {
	switch {
	case strings.TrimSpace(pw) == "":
		return errors.New("web.password 不可為空或全空白")
	case strings.TrimSpace(pw) == "change-me":
		return errors.New("web.password 不可使用預設密碼")
	case !utf8.ValidString(pw):
		return errors.New("web.password 必須是有效 UTF-8")
	case utf8.RuneCountInString(pw) < 8:
		return errors.New("web.password 至少需要 8 個字元")
	case len(pw) > 72:
		return errors.New("web.password 不可超過 72 個 UTF-8 位元組")
	}
	return nil
}

func HashPassword(pw string) (string, error) {
	if err := PasswordValid(pw); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", errors.New("無法產生密碼 hash")
	}
	return string(hash), nil
}

var bcryptFormat = regexp.MustCompile(`^\$2[aby]\$[0-9]{2}\$[./A-Za-z0-9]{53}$`)

func passwordHashValid(hash string) bool {
	if !bcryptFormat.MatchString(hash) {
		return false
	}
	_, err := bcrypt.Cost([]byte(hash))
	return err == nil
}

// CheckPassword 不重套新密碼強度規則，也不讓 bcrypt 截斷超長輸入。
func CheckPassword(hash, pw string) bool {
	return len(pw) <= 72 && passwordHashValid(hash) && bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if strings.EqualFold(node.Content[i].Value, key) {
			return node.Content[i+1]
		}
	}
	return nil
}

func uniqueConfigKeys(node *yaml.Node) bool {
	seen := map[string]bool{}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := strings.ToLower(node.Content[i].Value)
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func preparePasswordConfig(raw []byte) ([]byte, *string, error) {
	bad := errors.New("web 密碼設定無效；請只設定有效的 web.password_hash")
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	if decoder.Decode(&doc) != nil || len(doc.Content) != 1 {
		return nil, nil, bad
	}
	var extra yaml.Node
	if decoder.Decode(&extra) != io.EOF {
		return nil, nil, bad
	}
	var checked map[string]any
	if doc.Decode(&checked) != nil {
		return nil, nil, bad
	}
	root := doc.Content[0]
	if !uniqueConfigKeys(root) {
		return nil, nil, bad
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		switch strings.ToLower(root.Content[i].Value) {
		case "web.password", "web.password_hash":
			return nil, nil, bad
		}
	}
	if mappingValue(root, "<<") != nil {
		return nil, nil, bad
	}
	web := mappingValue(root, "web")
	if web == nil {
		return raw, nil, nil
	}
	if web.Kind != yaml.MappingNode {
		return nil, nil, bad
	}
	if !uniqueConfigKeys(web) {
		return nil, nil, bad
	}
	if mappingValue(web, "<<") != nil {
		return nil, nil, bad
	}
	plain, hash := mappingValue(web, "password"), mappingValue(web, "password_hash")
	if plain != nil && hash != nil {
		return nil, nil, bad
	}
	if hash != nil {
		if hash.Kind != yaml.ScalarNode || hash.Tag != "!!str" || !passwordHashValid(hash.Value) {
			return nil, nil, bad
		}
		return raw, nil, nil
	}
	if plain == nil {
		return raw, nil, nil
	}
	if plain.Kind != yaml.ScalarNode || plain.Tag != "!!str" {
		return nil, nil, bad
	}
	if len(plain.Value) > 72 {
		return nil, nil, errors.New("舊 web.password 超過 72 個 UTF-8 位元組；未進行遷移")
	}
	// 舊密碼不可經 alias/anchor 留在其他位置；不猜測該改哪些無關欄位。
	var aliases func(*yaml.Node) bool
	aliases = func(n *yaml.Node) bool {
		if n.Kind == yaml.AliasNode || n.Anchor != "" {
			return true
		}
		for _, c := range n.Content {
			if aliases(c) {
				return true
			}
		}
		return false
	}
	if aliases(&doc) {
		return nil, nil, bad
	}
	pw := plain.Value
	if pw == "" {
		return nil, nil, bad
	}
	generated, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return nil, nil, bad
	}
	for i := 0; i+1 < len(web.Content); i += 2 {
		if strings.EqualFold(web.Content[i].Value, "password") {
			web.Content[i].Value = "password_hash"
			web.Content[i+1].Value = string(generated)
			// 密碼欄位本身的註解不搬到新 hash；其他註解保留。
			web.Content[i].LineComment, web.Content[i+1].LineComment = "", ""
		}
	}
	var redactComments func(*yaml.Node)
	redactComments = func(n *yaml.Node) {
		n.HeadComment = strings.ReplaceAll(n.HeadComment, pw, "[redacted]")
		n.LineComment = strings.ReplaceAll(n.LineComment, pw, "[redacted]")
		n.FootComment = strings.ReplaceAll(n.FootComment, pw, "[redacted]")
		for _, c := range n.Content {
			redactComments(c)
		}
	}
	redactComments(&doc)
	body, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, nil, bad
	}
	return body, &pw, nil
}
