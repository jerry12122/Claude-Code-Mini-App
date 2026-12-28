package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/whatsnew"
)

func TestWhatsNewShownOnceAfterUpgrade(t *testing.T) {
	for _, upgraded := range []bool{false, true} {
		database, err := db.Open(t.TempDir() + "/whatsnew.db")
		if err != nil {
			t.Fatal(err)
		}
		if upgraded {
			if _, err := database.CreateSession("a", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent"); err != nil {
				t.Fatal(err)
			}
		}
		h := NewWhatsNewHandler(database)
		h.running = "0.35.0"
		app := fiber.New()
		app.Get("/whats-new", h.Get)
		app.Post("/whats-new/seen", h.Seen)
		features := func() int {
			res, err := app.Test(httptest.NewRequest("GET", "/whats-new", nil))
			if err != nil || res.StatusCode != 200 {
				t.Fatalf("GET: %v %v", res, err)
			}
			var n whatsnew.Note
			if err := json.NewDecoder(res.Body).Decode(&n); err != nil {
				t.Fatal(err)
			}
			return len(n.Features)
		}
		if got := features() > 0; got != upgraded {
			t.Errorf("upgraded=%v shown=%v", upgraded, got)
		}
		if res, err := app.Test(httptest.NewRequest("POST", "/whats-new/seen", nil)); err != nil || res.StatusCode != 204 {
			t.Fatalf("POST: %v %v", res, err)
		}
		if features() != 0 {
			t.Errorf("upgraded=%v: 看過後仍顯示", upgraded)
		}
		database.Close()
	}
}
