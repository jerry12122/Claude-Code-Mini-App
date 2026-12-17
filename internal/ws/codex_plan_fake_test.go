package ws

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/codex"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func setupWSFakeCodex(t *testing.T, scenario string) (cwd, trace string) {
	t.Helper()
	fixture := t.TempDir()
	fake := filepath.Join(fixture, "codex-protocol-test.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", fake, "./internal/codex")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake: %v\n%s", err, out)
	}
	t.Setenv("CODEX_BIN", fake)
	actual, err := codex.ResolveBin()
	if err != nil {
		t.Fatal(err)
	}
	wantInfo, err := os.Stat(fake)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(actual)
	if err != nil || !os.SameFile(wantInfo, gotInfo) {
		t.Fatalf("fake executable identity mismatch: %v", err)
	}
	home := filepath.Join(fixture, "home")
	cwd = filepath.Join(fixture, "cwd")
	for _, dir := range []string{home, cwd} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	trace = filepath.Join(fixture, "native-wire.jsonl")
	for key, val := range map[string]string{
		"HOME": home, "USERPROFILE": home, "CODEX_HOME": home, "CODEX_API_KEY": "synthetic-fixture-only",
		"FAKE_CODEX_APP_SERVER": "1", "FAKE_CODEX_SCENARIO": scenario, "FAKE_CODEX_TRACE": trace,
	} {
		t.Setenv(key, val)
	}
	return cwd, trace
}

// 真 WebSocket 連真 runner，執行檔是此測試編譯的 Codex 假程序。
func TestCodexPlanWSFakeCLI(t *testing.T) {
	cwd, trace := setupWSFakeCodex(t, "plan_questions_run_now")
	home := filepath.Join(filepath.Dir(cwd), "home")
	database, dial := startShareServer(t, "mcp_agent", "room_wake")
	s, err := database.CreateSessionRecord(db.Session{Name: "synthetic native roundtrip", AgentType: agent.TypeCodex, WorkDir: cwd})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateModel(s.ID, "fixture-model"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateEffort(s.ID, "high"); err != nil {
		t.Fatal(err)
	}
	_, share := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "fixture editor", time.Hour)
	owner, guest := dialClient(t, dial(s.ID, "")), dialClient(t, dial(s.ID, share.Guest.Token))
	mcp := dialClient(t, dial(s.ID, "")+"?fixture_source=mcp_agent")
	wake := dialClient(t, dial(s.ID, "")+"?fixture_source=room_wake")
	for _, client := range []*wsClient{owner, guest, mcp, wake} {
		client.await(t, "sync", isType("sync"))
	}
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	owner.await(t, "owner changed to Plan", isType("codex_mode_changed"))
	for _, client := range []*wsClient{guest, mcp, wake} {
		client.send(t, map[string]any{"type": "input", "request_id": "no-automated-plan", "data": "do not start"})
		if got := client.await(t, "rejected source", isType("input_rejected")); got["code"] != "unsupported" {
			t.Fatal(got)
		}
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatal("unsupported source started the child")
	}
	owner.send(t, map[string]any{"type": "input", "request_id": "old-plan", "data": "wait for RunNow"})
	old := owner.await(t, "first real child question", isType("question_request"))["question"].(map[string]any)["request_id"]
	owner.send(t, map[string]any{"type": "input", "request_id": "go-plan", "data": "synthetic Plan prompt"})
	owner.await(t, "next queued", func(m map[string]any) bool { return m["type"] == "input_accepted" && m["request_id"] == "go-plan" })
	items, err := database.ListQueuedMessages(s.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("queued Plan inputs: %v %v", items, err)
	}
	owner.send(t, map[string]any{"type": "queue_run_now", "id": items[0].ID})
	q := owner.await(t, "successor child question", func(m map[string]any) bool {
		return m["type"] == "question_request" && m["question"].(map[string]any)["request_id"] != old
	})["question"].(map[string]any)
	answer := map[string]any{"type": "question_answer", "request_id": q["request_id"], "answers": []map[string]any{
		{"question_id": "choice", "selected": []string{"Yes"}},
		{"question_id": "secret", "text": "WS_PRIVATE_ANSWER"},
	}}
	for _, client := range []*wsClient{guest, mcp, wake} {
		client.send(t, answer)
		if got := client.await(t, "non-owner cannot answer live request", isType("question_error")); !strings.Contains(got["content"].(string), "擁有者") {
			t.Fatal(got)
		}
	}
	owner.send(t, answer)
	owner.await(t, "native answer selected", func(m map[string]any) bool {
		return m["type"] == "question_resolved" && m["request_id"] == q["request_id"]
	})
	waitFor(t, "Plan child exit", func() bool { return !taskIsActive(s.ID) })
	t.Setenv("FAKE_CODEX_SCENARIO", "setter_happy")
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "exec"})
	owner.await(t, "Default committed", func(m map[string]any) bool { return m["type"] == "codex_mode_changed" && m["value"] == "exec" })
	t.Setenv("FAKE_CODEX_SCENARIO", "exec_resume_probe")
	owner.send(t, map[string]any{"type": "input", "request_id": "go-exec", "data": "synthetic exec continuation"})
	owner.await(t, "resume exec output", func(m map[string]any) bool { return m["type"] == "delta" && m["content"] == "ordinary-exec-resumed" })
	waitFor(t, "exec child exit", func() bool { return !taskIsActive(s.ID) })
	cur, err := database.GetSession(s.ID)
	if err != nil || cur.CodexMode != "exec" || cur.AgentSessionID != "thr_plan_new_1" {
		t.Fatalf("session continuity failed: %+v %v", cur, err)
	}
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	history, _ := json.Marshal(msgs)
	if strings.Contains(string(history), "WS_PRIVATE_ANSWER") {
		t.Fatal("secret leaked into history")
	}
	raw, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var starts [][]string
	var alive int
	var methods []string
	var replyCount int
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var event struct {
			Kind, Method, CWD, Home string
			CodexHome               string `json:"codex_home"`
			UserProfile             string `json:"user_profile"`
			PID                     int
			Args                    []string
			Message                 json.RawMessage
			ExitCode                int `json:"exit_code"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		switch event.Kind {
		case "start":
			if alive != 0 {
				t.Fatalf("child %d was still running as child %d started", alive, event.PID)
			}
			alive = event.PID
			starts = append(starts, event.Args)
			if event.CWD != cwd || event.Home != home || event.CodexHome != home || event.UserProfile != home {
				t.Fatal("isolated child working directory or HOME mismatch")
			}
		case "exit":
			if event.PID != alive || event.ExitCode != 0 {
				t.Fatalf("unexpected fake child exit %d, code %d", event.PID, event.ExitCode)
			}
			alive = 0
		case "stdin":
			methods = append(methods, event.Method)
			if event.Method == "" && strings.Contains(string(event.Message), `"id":"question-rpc"`) {
				if !strings.Contains(string(event.Message), `"secret":{"answers":["WS_PRIVATE_ANSWER"]}`) {
					t.Fatal("missing scoped secret response")
				}
				replyCount++
			}
			if event.Method == "thread/settings/update" && (!strings.Contains(string(event.Message), `"mode":"default"`) || !strings.Contains(string(event.Message), `"developer_instructions":null`)) {
				t.Fatal("setter did not select the builtin Default")
			}
		}
	}
	if replyCount != 1 || alive != 0 {
		t.Fatalf("reply count=%d or child still present=%d", replyCount, alive)
	}
	if !slices.Equal(methods, []string{"initialize", "initialized", "thread/start", "turn/start", "turn/interrupt", "initialize", "initialized", "thread/resume", "turn/start", "", "initialize", "initialized", "thread/resume", "thread/settings/update"}) {
		t.Fatalf("unexpected protocol sequence: %v", methods)
	}
	// 回到 exec 後，回覆選項規則走 developer_instructions（與 codex runner 的引號方式相同）。
	rule, _ := json.Marshal(replyOptionsRule)
	if len(starts) != 4 || !slices.Equal(starts[0], []string{"app-server"}) || !slices.Equal(starts[1], []string{"app-server"}) || !slices.Equal(starts[2], []string{"app-server"}) ||
		!slices.Equal(starts[3], []string{"exec", "resume", "thr_plan_new_1", "--json", "--skip-git-repo-check", "--dangerously-bypass-approvals-and-sandbox", "-m", "fixture-model", "-c", "model_reasoning_effort=high", "-c", "developer_instructions=" + string(rule), "synthetic exec continuation"}) {
		t.Fatalf("unexpected child argv: %v", starts)
	}
	t.Logf("SameFile confirmed, isolated cwd/HOME/USERPROFILE/CODEX_HOME, steps=%v, children exited=%d, owned_processes_left=0", methods, len(starts))
}
