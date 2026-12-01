package config

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/bcrypt"
)

// 僅合成密碼；失敗訊息不印原文或完整設定。
const symbolPassword = "  Ab'\"\\#:$`!?[]{}()<>|&;=+_%~/中文  "

func TestPasswordByteBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, pw string
		ok       bool
	}{
		{"eight", "12345678", true}, {"spaces count without normalization", " 123456 ", true},
		{"all symbols and unicode", symbolPassword, true}, {"seven", "1234567", false},
		{"blank", "        ", false}, {"default", "change-me", false},
		{"72 bytes", strings.Repeat("x", 72), true}, {"73 bytes", strings.Repeat("x", 73), false},
		{"unicode 72 bytes", strings.Repeat("界", 24), true}, {"unicode over 72", strings.Repeat("界", 25), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if (PasswordValid(tc.pw) == nil) != tc.ok {
				t.Fatal("password validation boundary mismatch")
			}
		})
	}
}

func TestRenderStoresOnlyBcrypt(t *testing.T) {
	for _, pw := range []string{symbolPassword, strings.Repeat("x", 72), strings.Repeat("界", 24)} {
		raw, err := RenderConfig(SetupInput{Password: pw, Port: 8091, DBPath: "./synthetic.db"})
		if err != nil {
			t.Fatal("render failed")
		}
		var doc struct {
			Web map[string]any `yaml:"web"`
		}
		if yaml.Unmarshal(raw, &doc) != nil {
			t.Fatal("invalid rendered YAML")
		}
		if _, ok := doc.Web["password"]; ok {
			t.Fatal("rendered config still contains legacy password field")
		}
		hash, _ := doc.Web["password_hash"].(string)
		cost, err := bcrypt.Cost([]byte(hash))
		if err != nil || cost != bcrypt.DefaultCost {
			t.Fatal("missing valid DefaultCost bcrypt hash")
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) != nil {
			t.Fatal("password bytes changed")
		}
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(strings.TrimSpace(pw))) == nil && strings.TrimSpace(pw) != pw {
			t.Fatal("password was trimmed")
		}
		if bytes.Contains(raw, []byte(pw)) {
			t.Fatal("password leaked to config")
		}
	}
	if _, err := RenderConfig(SetupInput{Password: strings.Repeat("x", 73)}); err == nil {
		t.Fatal("render accepted overlong password")
	}
}

func passwordLoadFixture(t *testing.T, raw []byte) (*Config, error) {
	t.Helper()
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("config.yaml", raw, 0600); err != nil {
		t.Fatal(err)
	}
	return Load()
}

func TestPasswordLegacyMigratesWithoutPlaintext(t *testing.T) {
	raw, err := yaml.Marshal(map[string]any{"web": map[string]any{"password": symbolPassword}, "unrelated": map[string]any{"retain": "yes"}})
	if err != nil {
		t.Fatal(err)
	}
	raw = append([]byte("# retain comment\n"), raw...)
	cfg, err := passwordLoadFixture(t, raw)
	if err != nil {
		t.Fatal("legacy load failed")
	}
	after, err := os.ReadFile("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Web       map[string]any `yaml:"web"`
		Unrelated map[string]any `yaml:"unrelated"`
	}
	if yaml.Unmarshal(after, &doc) != nil {
		t.Fatal("invalid migrated YAML")
	}
	hash, _ := doc.Web["password_hash"].(string)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(symbolPassword)) != nil {
		t.Fatal("legacy password was not migrated")
	}
	if _, ok := doc.Web["password"]; ok || cfg.Web.Password != "" {
		t.Fatal("legacy plaintext retained")
	}
	if doc.Unrelated["retain"] != "yes" || !bytes.Contains(after, []byte("# retain comment")) {
		t.Fatal("unrelated YAML lost")
	}
	entries, _ := os.ReadDir(".")
	if len(entries) != 1 {
		t.Fatal("migration left sidecar or backup")
	}
}

func TestPasswordConfigFailsClosed(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("synthetic-only"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, body string }{
		{"invalid hash", "no_auth: true\nweb:\n  password_hash: invalid\n"},
		{"dual fields", "no_auth: true\nweb:\n  password: synthetic-only\n  password_hash: " + string(hash) + "\n"},
		{"overlong legacy even with bot", "bot_token: synthetic\nweb:\n  password: " + strings.Repeat("x", 73) + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := passwordLoadFixture(t, []byte(tc.body))
			if err == nil || errors.Is(err, ErrConfigMissing) {
				t.Fatal("invalid authentication config did not fail closed")
			}
			if strings.Contains(tc.name, "overlong legacy") && !strings.Contains(err.Error(), "72") {
				t.Fatal("overlong legacy password requires an explicit byte-limit error")
			}
			if strings.Contains(err.Error(), "synthetic-only") || strings.Contains(err.Error(), string(hash)) {
				t.Fatal("authentication material leaked in error")
			}
			after, _ := os.ReadFile("config.yaml")
			if !bytes.Equal(after, []byte(tc.body)) {
				t.Fatal("rejected config was modified")
			}
		})
	}
}

func TestPasswordLegacyAlreadyAllowedWithBot(t *testing.T) {
	_, err := passwordLoadFixture(t, []byte("bot_token: synthetic\nweb:\n  password: ':'\n"))
	if err != nil {
		t.Fatal("previously legal password was rejected")
	}
	raw, _ := os.ReadFile("config.yaml")
	var doc struct {
		Web struct {
			Hash string `yaml:"password_hash"`
		} `yaml:"web"`
	}
	if yaml.Unmarshal(raw, &doc) != nil || !CheckPassword(doc.Web.Hash, ":") {
		t.Fatal("legacy password bytes changed")
	}
}

func TestPasswordConfigCannotHideCredentialsInMerge(t *testing.T) {
	for _, raw := range []string{
		"bot_token: synthetic\ndefaults: &base\n  password: synthetic-only\nweb:\n  <<: *base\n",
		"no_auth: true\ndefaults: &base\n  password_hash: invalid\nweb:\n  <<: *base\n",
		"no_auth: true\n---\nweb:\n  password: synthetic-only\n",
	} {
		cfg, err := passwordLoadFixture(t, []byte(raw))
		if err == nil || cfg != nil {
			t.Error("hidden authentication config did not fail closed")
		}
	}
}

func TestPasswordConfigCaseCollision(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("synthetic-only"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("no_auth: true\nweb:\n  password_hash: '" + string(hash) + "'\n  Password_Hash: '" + string(hash) + "'\n")
	cfg, err := passwordLoadFixture(t, raw)
	if err == nil || cfg != nil {
		t.Fatal("ambiguous authentication keys accepted")
	}
}

func TestPasswordConfigRejectsDottedCredentials(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("other-synthetic"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []struct{ name, value string }{
		{"web.password", "synthetic-secret"},
		{"WEB.PASSWORD", "synthetic-secret"},
		{"WeB.PassWord", "synthetic-secret"},
		{"web.password_hash", string(hash)},
		{"WEB.PASSWORD_HASH", string(hash)},
		{"WeB.PassWord_Hash", string(hash)},
	} {
		for _, nested := range []struct{ name, body string }{
			{"alone", ""},
			{"with legacy", "web:\n  password: synthetic-secret\n"},
			{"with hash", "web:\n  password_hash: '" + string(hash) + "'\n"},
		} {
			t.Run(key.name+"/"+nested.name, func(t *testing.T) {
				raw := []byte("no_auth: true\n" + nested.body + key.name + ": '" + key.value + "'\n")
				cfg, err := passwordLoadFixture(t, raw)
				if err == nil || cfg != nil || errors.Is(err, ErrConfigMissing) {
					t.Error("dotted authentication key did not fail closed")
				}
				if err != nil && (strings.Contains(err.Error(), "synthetic-secret") || strings.Contains(err.Error(), string(hash))) {
					t.Error("rejected authentication material leaked in error")
				}
				after, err := os.ReadFile("config.yaml")
				if err != nil || !bytes.Equal(after, raw) {
					t.Error("rejected config was modified")
				}
				assertNoTemp(t, ".", "config.yaml")
			})
		}
	}
}

func TestPasswordValidationErrorDoesNotEchoInput(t *testing.T) {
	for _, pw := range []string{"change-me", "1234567", strings.Repeat("x", 73)} {
		err := PasswordValid(pw)
		if err == nil || strings.Contains(err.Error(), pw) {
			t.Fatal("validation error echoed rejected password")
		}
	}
}
