package ws

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestQueuePauseReason(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/pause.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("s", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetSessionLastError(s.ID, "額度守門"); err != nil {
		t.Fatal(err)
	}
	if got := queuePauseReason(database, s.ID, true); got != "額度守門" {
		t.Fatalf("暫停時應帶原因: %q", got)
	}
	if got := queuePauseReason(database, s.ID, false); got != "" {
		t.Fatalf("沒暫停不該帶原因: %q", got)
	}
}
