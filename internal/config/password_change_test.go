package config

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"
	"golang.org/x/crypto/bcrypt"
)

func TestPasswordChangeRejectsPropagatingAnchors(t *testing.T) {
	oldHash, err := bcrypt.GenerateFromPassword([]byte("synthetic-old"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte("synthetic-new"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, body string }{
		{"hash scalar", "web:\n  password_hash: &shared '" + string(oldHash) + "'\nmcp_token: *shared\n"},
		{"web mapping", "web: &shared\n  password_hash: '" + string(oldHash) + "'\nmirror: *shared\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			cfg, err := passwordLoadFixture(t, raw)
			if err != nil {
				t.Fatal("read-only Load unexpectedly rejected anchored config")
			}
			oldMCP := cfg.McpToken
			err = cfg.SavePasswordHash(string(oldHash), string(newHash))
			if err == nil {
				t.Error("password update accepted a propagating anchor")
			} else if strings.Contains(err.Error(), string(oldHash)) || strings.Contains(err.Error(), string(newHash)) {
				t.Error("password update error disclosed a hash")
			}
			after, readErr := os.ReadFile("config.yaml")
			if readErr != nil || !bytes.Equal(after, raw) {
				t.Error("rejected password update modified config")
			}
			if cfg.Web.PasswordHash != string(oldHash) || cfg.McpToken != oldMCP {
				t.Error("rejected password update modified in-memory config")
			}
			assertNoTemp(t, ".", "config.yaml")
		})
	}
}

func TestPasswordChangePreservesUnrelatedAlias(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("synthetic-old"), bcrypt.MinCost)
	next, _ := bcrypt.GenerateFromPassword([]byte("synthetic-new"), bcrypt.MinCost)
	cfg, err := passwordLoadFixture(t, []byte("unrelated: &other keep\nmirror: *other\nweb:\n  password_hash: '"+string(hash)+"'\n"))
	if err != nil || cfg.SavePasswordHash(string(hash), string(next)) != nil {
		t.Fatal("unrelated anchor prevented password update")
	}
	after, err := os.ReadFile("config.yaml")
	var values map[string]any
	if err != nil || yaml.Unmarshal(after, &values) != nil || values["unrelated"] != "keep" || values["mirror"] != "keep" {
		t.Fatal("unrelated alias semantics changed")
	}
	loaded, err := Load()
	if err != nil || !CheckPassword(loaded.Web.PasswordHash, "synthetic-new") {
		t.Fatal("updated password did not survive reload")
	}
}

func TestPasswordChangeFile(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("synthetic-old"), bcrypt.MinCost)
	next, _ := bcrypt.GenerateFromPassword([]byte("synthetic-new"), bcrypt.MinCost)
	raw := []byte("# keep comment\nno_auth: true\nunrelated: keep\nweb:\n  password_hash: '" + string(hash) + "'\n")
	cfg, err := passwordLoadFixture(t, raw)
	if err != nil {
		t.Fatal(err)
	}
	lock := []byte("unknown owner")
	if os.WriteFile("config.yaml.password-migration.lock", lock, 0600) != nil {
		t.Fatal("fixture lock")
	}
	if cfg.SavePasswordHash(string(hash), string(next)) == nil {
		t.Fatal("conflicting lock ignored")
	}
	after, _ := os.ReadFile("config.yaml")
	owner, _ := os.ReadFile("config.yaml.password-migration.lock")
	if !bytes.Equal(after, raw) || !bytes.Equal(owner, lock) {
		t.Fatal("failed change changed original or another lock")
	}
	if os.Remove("config.yaml.password-migration.lock") != nil {
		t.Fatal("fixture unlock")
	}
	if cfg.SavePasswordHash(string(next), string(hash)) == nil {
		t.Fatal("stale expected hash accepted")
	}
	after, _ = os.ReadFile("config.yaml")
	if !bytes.Equal(after, raw) {
		t.Fatal("stale change modified file")
	}
	if cfg.SavePasswordHash(string(hash), string(next)) != nil {
		t.Fatal("valid update failed")
	}
	after, _ = os.ReadFile("config.yaml")
	if !bytes.Contains(after, []byte("# keep comment")) || !bytes.Contains(after, []byte("unrelated: keep")) {
		t.Fatal("unrelated content lost")
	}
	loaded, err := Load()
	if err != nil || !CheckPassword(loaded.Web.PasswordHash, "synthetic-new") {
		t.Fatal("reload mismatch")
	}
	assertNoTemp(t, ".", "config.yaml")
}

func TestPasswordChangeFileConcurrent(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("synthetic-old"), bcrypt.MinCost)
	next, _ := bcrypt.GenerateFromPassword([]byte("synthetic-new"), bcrypt.MinCost)
	cfg, err := passwordLoadFixture(t, []byte("web:\n  password_hash: '"+string(hash)+"'\n"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; results <- cfg.SavePasswordHash(string(hash), string(next)) }()
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("commits=%d", success)
	}
	loaded, err := Load()
	if err != nil || !CheckPassword(loaded.Web.PasswordHash, "synthetic-new") {
		t.Fatal("concurrent file result mismatch")
	}
}
