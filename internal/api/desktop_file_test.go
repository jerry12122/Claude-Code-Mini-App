package api

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestDesktopFileUnknownToken(t *testing.T) {
	app := fiber.New()
	app.Get("/desktop-files/:token", DesktopFile)
	resp, err := app.Test(httptest.NewRequest("GET", "/desktop-files/..%2F..%2Fconfig.yaml", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("沒有對應的代碼不能讀到任何檔案: %d", resp.StatusCode)
	}
}
