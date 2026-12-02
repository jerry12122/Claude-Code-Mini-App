package db

import (
	"database/sql"
	"encoding/json"
	"testing"
)

func TestCodexModeMigrationPreservesOldSessions(t *testing.T) {
	path := t.TempDir() + "/legacy_codex.db"
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			agent_type TEXT NOT NULL DEFAULT 'claude',
			agent_session_id TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			work_dir TEXT NOT NULL DEFAULT '',
			permission_mode TEXT NOT NULL DEFAULT 'default',
			allowed_tools TEXT NOT NULL DEFAULT '',
			last_active TEXT NOT NULL DEFAULT (datetime('now')),
			disguise_agent TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO sessions (id, agent_type, agent_session_id, name, permission_mode)
		VALUES ('old-codex', 'codex', 'thread-123', '舊 Codex 會話', 'default');
	`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	var colCount int
	if err := d.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sessions') WHERE name = 'codex_mode'`).Scan(&colCount); err != nil {
		t.Fatal(err)
	}
	if colCount != 1 {
		t.Fatalf("sessions 缺少 codex_mode 欄位: count=%d", colCount)
	}

	if err := d.AddMessage("old-codex", "user", "舊訊息保留", ""); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateModel("old-codex", "gpt-5.2-codex"); err != nil {
		t.Fatal(err)
	}
	if err := d.UpdateEffort("old-codex", "high"); err != nil {
		t.Fatal(err)
	}

	s, err := d.GetSession("old-codex")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["codex_mode"] != "exec" {
		t.Fatalf("舊 Codex 會話 JSON codex_mode 應預設 exec，got=%v (raw=%s)", decoded["codex_mode"], b)
	}
	if s.AgentSessionID != "thread-123" || s.Model != "gpt-5.2-codex" || s.Effort != "high" {
		t.Fatalf("遷移不得改變原 thread/model/effort：%+v", s)
	}
	msgs, err := d.ListMessages("old-codex")
	if err != nil || len(msgs) != 1 || msgs[0].Content != "舊訊息保留" {
		t.Fatalf("遷移不得改變歷史訊息：%+v %v", msgs, err)
	}
}

func TestCodexModeDefaultsOnNewSessions(t *testing.T) {
	d, err := Open(t.TempDir() + "/new.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	for _, at := range []string{"codex", "claude"} {
		s, err := d.CreateSession("s-"+at, "", "", "default", at, nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(b, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded["codex_mode"] != "exec" {
			t.Fatalf("%s 預設 JSON codex_mode 應為 exec，got=%v", at, decoded["codex_mode"])
		}
	}
}
