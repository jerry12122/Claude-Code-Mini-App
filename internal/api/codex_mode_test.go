package api

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestCreateSessionCodexMode(t *testing.T) {
	cases := []struct {
		name       string
		payload    string
		wantStatus int
		wantMode   string
	}{
		{"ordinary_codex_absent", `{"name":"c1","agent_type":"codex"}`, 201, "exec"},
		{"ordinary_claude_absent", `{"name":"c2","agent_type":"claude"}`, 201, "exec"},
		{"codex_exec", `{"name":"ce","agent_type":"codex","codex_mode":"exec"}`, 201, "exec"},
		{"codex_questions", `{"name":"cq","agent_type":"codex","codex_mode":"questions"}`, 201, "questions"},
		{"codex_invalid_plan", `{"name":"bad1","agent_type":"codex","codex_mode":"plan"}`, 400, ""},
		{"codex_invalid_empty", `{"name":"bad2","agent_type":"codex","codex_mode":""}`, 400, ""},
		{"codex_invalid_upper", `{"name":"bad3","agent_type":"codex","codex_mode":"EXEC"}`, 400, ""},
		{"codex_invalid_null", `{"name":"bad4","agent_type":"codex","codex_mode":null}`, 400, ""},
		{"codex_invalid_number", `{"name":"bad5","agent_type":"codex","codex_mode":123}`, 400, ""},
		{"non_codex_claude_questions", `{"name":"nc1","agent_type":"claude","codex_mode":"questions"}`, 400, ""},
		{"non_codex_claude_exec", `{"name":"nc2","agent_type":"claude","codex_mode":"exec"}`, 400, ""},
		{"non_codex_cursor_questions", `{"name":"nc3","agent_type":"cursor","codex_mode":"questions"}`, 400, ""},
		{"non_codex_telegram_disguise", `{"name":"nc4","agent_type":"codex","work_dir":"tg://alice","codex_mode":"questions"}`, 400, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database := testDB(t)
			app := fiber.New()
			h := NewSessionHandler(database)
			app.Post("/sessions", h.Create)
			app.Get("/sessions", h.List)

			req := httptest.NewRequest("POST", "/sessions", strings.NewReader(tc.payload))
			req.Header.Set("Content-Type", "application/json")
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()

			if res.StatusCode != tc.wantStatus {
				t.Fatalf("status=%d want %d: %s", res.StatusCode, tc.wantStatus, body)
			}
			rows, err := database.ListSessions()
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantStatus != 201 {
				if len(rows) != 0 {
					t.Fatalf("被拒絕的建立不應留下資料列: %+v", rows)
				}
				return
			}
			if len(rows) != 1 {
				t.Fatalf("expected 1 session, got %d", len(rows))
			}
			var created map[string]any
			if err := json.Unmarshal(body, &created); err != nil {
				t.Fatal(err)
			}
			if created["codex_mode"] != tc.wantMode {
				t.Fatalf("create response codex_mode=%v want %q (body=%s)", created["codex_mode"], tc.wantMode, body)
			}

			listRes, err := app.Test(httptest.NewRequest("GET", "/sessions", nil))
			if err != nil {
				t.Fatal(err)
			}
			listBody, _ := io.ReadAll(listRes.Body)
			listRes.Body.Close()
			var list []map[string]any
			if err := json.Unmarshal(listBody, &list); err != nil || len(list) != 1 {
				t.Fatalf("GET /sessions failed: %v (%s)", err, listBody)
			}
			if list[0]["codex_mode"] != tc.wantMode {
				t.Fatalf("list codex_mode=%v want %q", list[0]["codex_mode"], tc.wantMode)
			}
		})
	}
}

func TestGuestProjectionIncludesCodexMode(t *testing.T) {
	database := testDB(t)
	h := NewSessionHandler(database)
	sh := NewShareHandler(database, ShareHooks{}, nil)
	app := fiber.New()
	app.Post("/sessions", h.Create)
	app.Get("/guest/me", func(c *fiber.Ctx) error {
		c.Locals("share_guest_token", c.Query("tok"))
		return sh.Me(c)
	})

	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(`{"name":"codex-q","agent_type":"codex","codex_mode":"questions","system_instruction":"secret-inst"}`))
	req.Header.Set("Content-Type", "application/json")
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		ID        string `json:"id"`
		CodexMode string `json:"codex_mode"`
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 201 || json.Unmarshal(body, &created) != nil || created.CodexMode != "questions" {
		t.Fatalf("setup create questions failed: %d %s", res.StatusCode, body)
	}

	share, err := database.CreateShare(created.ID, db.ShareRoleEditor, db.ShareModeLive, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ga, err := database.TryJoin(share.Token, share.PIN, "編輯訪客")
	if err != nil {
		t.Fatal(err)
	}

	meRes, err := app.Test(httptest.NewRequest("GET", "/guest/me?tok="+ga.Guest.Token, nil))
	if err != nil {
		t.Fatal(err)
	}
	meBody, _ := io.ReadAll(meRes.Body)
	meRes.Body.Close()
	if meRes.StatusCode != 200 {
		t.Fatalf("GET /guest/me status=%d body=%s", meRes.StatusCode, meBody)
	}
	if strings.Contains(string(meBody), "secret-inst") || strings.Contains(string(meBody), "system_instruction") {
		t.Fatalf("guest projection leaked secret instruction: %s", meBody)
	}
	var me map[string]any
	if err := json.Unmarshal(meBody, &me); err != nil {
		t.Fatal(err)
	}
	sess, ok := me["session"].(map[string]any)
	if !ok || sess["codex_mode"] != "questions" {
		t.Fatalf("guest session projection codex_mode=%v want questions (body=%s)", sess, meBody)
	}
}
