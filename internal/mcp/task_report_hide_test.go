package mcp

import (
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestGetMessagesKeepsTaskReports(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/mcp-report.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("pm", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddTaskReportMessage(s.ID, "任務結果：給總管", db.TaskReportAuthorPref+"room", ""); err != nil {
		t.Fatal(err)
	}
	d := &deps{db: database}
	_, out, err := d.getMessages(t.Context(), nil, getMessagesIn{SessionID: s.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Messages) != 1 || out.Messages[0].Content != "任務結果：給總管" {
		t.Fatalf("MCP 應讀到完整回報: %+v", out.Messages)
	}
}
