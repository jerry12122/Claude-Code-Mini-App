package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestMessagesHideTaskReportsAndKeepLimit(t *testing.T) {
	database := testDB(t)
	s, err := database.CreateSession("pm", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	first, err := database.AddUserMessageWithAttachments(s.ID, "先問", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "claude", "先答", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddTaskReportMessage(s.ID, "任務結果：秘密", db.TaskReportAuthorPref+"room", ""); err != nil {
		t.Fatal(err)
	}
	last, err := database.AddUserMessageWithAttachments(s.ID, "再問", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	app := fiber.New()
	h := NewSessionHandler(database)
	app.Get("/sessions/:id/messages", func(c *fiber.Ctx) error {
		if c.Query("snapshot") == "1" {
			c.Locals("share_snapshot_msg_id", last.ID)
		}
		return h.Messages(c)
	})

	res, err := app.Test(httptest.NewRequest("GET", "/sessions/"+s.ID+"/messages?limit=2", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var rows []db.Message
	if err := json.NewDecoder(res.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Content != "先答" || rows[1].ID != last.ID {
		t.Fatalf("limit 應略過隱藏回報: %+v", rows)
	}

	res, err = app.Test(httptest.NewRequest("GET", fmt.Sprintf("/sessions/%s/messages?before=%d&limit=2", s.ID, last.ID), nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != first.ID || rows[1].Content != "先答" {
		t.Fatalf("往前載入應略過隱藏回報: %+v", rows)
	}

	res, err = app.Test(httptest.NewRequest("GET", "/sessions/"+s.ID+"/messages?snapshot=1", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if db.IsTaskReportAuthor(row.Author) || row.Content == "任務結果：秘密" {
			t.Fatalf("分享快照不該看到回報: %+v", row)
		}
	}
}
