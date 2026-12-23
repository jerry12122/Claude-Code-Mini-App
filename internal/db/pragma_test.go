package db

import (
	"strings"
	"testing"
)

// DSN 參數寫錯時 modernc 會靜默忽略；這裡直接驗證 pragma 真的生效。
func TestOpen_PragmasApplied(t *testing.T) {
	database, err := Open(t.TempDir() + "/pragma.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var jm string
	var bt int
	if err := database.QueryRow(`PRAGMA journal_mode`).Scan(&jm); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRow(`PRAGMA busy_timeout`).Scan(&bt); err != nil {
		t.Fatal(err)
	}
	if jm != "wal" || bt != 5000 {
		t.Fatalf("journal_mode=%s busy_timeout=%d", jm, bt)
	}
}

// 測試執行檔關掉 fsync（見 dsn）；正式執行的連線字串不能帶到這個設定。
func TestOpen_SynchronousOffOnlyInTests(t *testing.T) {
	if strings.Contains(dsn("x.db", false), "synchronous") {
		t.Fatalf("正式執行的連線字串不該改 synchronous: %s", dsn("x.db", false))
	}
	database, err := Open(t.TempDir() + "/sync.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var sync int
	if err := database.QueryRow(`PRAGMA synchronous`).Scan(&sync); err != nil {
		t.Fatal(err)
	}
	if sync != 0 {
		t.Fatalf("測試中 synchronous=%d，應為 0（OFF）", sync)
	}
}
