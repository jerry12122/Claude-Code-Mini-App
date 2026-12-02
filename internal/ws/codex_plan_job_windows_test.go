//go:build windows

package ws

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"golang.org/x/sys/windows"
)

// The runtime overlay faults only OpenProcess for the observed fixture PID.
func TestCodexPlanWSJobCleanup(t *testing.T) {
	if os.Getenv("MINIAPP_JOB_FAULT_FIXTURE") != "1" {
		t.Skip("requires runtime Job fault overlay")
	}
	for _, mode := range []string{"permanent", "transient", "unsaved-diagnostic"} {
		t.Run(mode, func(t *testing.T) {
			cwd, trace := setupWSFakeCodex(t, "plan_questions_job_cleanup")
			faultTrace := trace + ".job"
			t.Setenv("MINIAPP_JOB_FAULT_TRACE", faultTrace)
			t.Setenv("MINIAPP_JOB_FAULT_MODE", mode)
			database, dial := startShareServer(t, "room_wake")
			create := func(mode string) *db.Session {
				t.Helper()
				s, err := database.CreateSessionRecord(db.Session{Name: "synthetic", AgentType: agent.TypeCodex, CodexMode: mode, WorkDir: cwd, Model: "fixture-model"})
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			s, pm := create(db.CodexModeQuestions), create(db.CodexModeExec)
			room, err := database.CreateRoom("synthetic", []db.RoomMember{{SessionID: pm.ID, Role: db.RoomRolePM}, {SessionID: s.ID, Role: db.RoomRoleWorker}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := database.DispatchRoomJob(room.ID, pm.ID, s.ID, "must reject"); err != db.ErrCodexQuestionsSource {
				t.Fatalf("automated Plan admission: %v", err)
			}
			a, b := dialClient(t, dial(s.ID, "")), dialClient(t, dial(s.ID, ""))
			a.await(t, "owner sync", isType("sync"))
			b.await(t, "other owner sync", isType("sync"))
			a.send(t, map[string]any{"type": "input", "request_id": "first", "data": "wait for RunNow"})
			first := a.await(t, "question from first child", isType("question_request"))["question"].(map[string]any)["request_id"]
			readTrace := func() (starts int, pid uint32) {
				t.Helper()
				raw, err := os.ReadFile(trace)
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
					var row struct {
						Kind string
						PID  uint32
					}
					if err := json.Unmarshal([]byte(line), &row); err != nil {
						t.Fatal(err)
					}
					switch row.Kind {
					case "start":
						starts++
					case "grandchild_spawned":
						pid = row.PID
					}
				}
				return
			}
			_, pid := readTrace()
			h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
			if err != nil {
				t.Fatalf("owned child %d: %v", pid, err)
			}
			defer windows.CloseHandle(h)
			if status, err := windows.WaitForSingleObject(h, 0); err != nil || status != uint32(windows.WAIT_TIMEOUT) {
				t.Fatalf("owned child %d failed live check: %d %v", pid, status, err)
			}
			t.Setenv("MINIAPP_JOB_FAULT_PID", strconv.FormatUint(uint64(pid), 10))
			if mode == "unsaved-diagnostic" {
				_, err := database.Exec(`CREATE TRIGGER deny_cleanup_diagnostic BEFORE UPDATE OF last_error_text ON sessions WHEN OLD.codex_cleanup_pending = 1
 BEGIN SELECT RAISE(FAIL, 'fixture refused cleanup diagnostic'); END`)
				if err != nil {
					t.Fatal(err)
				}
			}
			// Trusted fixture: bind the active assistant to a report row without going through
			// (or changing) the external Room dispatch guard.
			job, err := database.Exec(`INSERT INTO room_jobs(room_id, pm_id, worker_id, title, task_text, assistant_id)
			 SELECT ?, ?, ?, 'fixture', 'fixture', id FROM messages WHERE session_id = ? AND status = 'pending'`, room.ID, pm.ID, s.ID, s.ID)
			if err != nil {
				t.Fatal(err)
			}
			id, err := job.LastInsertId()
			if err != nil || id <= 0 {
				t.Fatalf("missing fixture Room row: %d %v", id, err)
			}
			a.send(t, map[string]any{"type": "input", "request_id": "next", "data": "next synthetic turn"})
			a.await(t, "next input queued", func(m map[string]any) bool { return m["type"] == "input_accepted" && m["request_id"] == "next" })
			queue, err := database.ListQueuedMessages(s.ID)
			if err != nil || len(queue) != 1 {
				t.Fatalf("queue: %v %v", queue, err)
			}
			taskManager.mu.Lock()
			oldDone := taskManager.tasks[s.ID].done
			taskManager.mu.Unlock()
			runNow := map[string]any{"type": "queue_run_now", "id": queue[0].ID}
			if mode != "transient" {
				a.send(t, runNow)
			} else {
				a.send(t, map[string]any{"type": "interrupt"})
			}
			select {
			case <-oldDone:
			case <-time.After(5 * time.Second):
				t.Fatal("first turn did not finish")
			}
			if status, err := windows.WaitForSingleObject(h, 1000); err != nil || status != windows.WAIT_OBJECT_0 {
				t.Fatalf("owned child %d still alive: %d %v", pid, status, err)
			}
			raw, err := os.ReadFile(faultTrace)
			if err != nil || !strings.Contains(string(raw), fmt.Sprintf("denied %d", pid)) || !strings.Contains(string(raw), "real TerminateJobObject err=<nil>") {
				t.Fatalf("missing real Job fault or termination: %q %v", raw, err)
			}
			t.Logf("descendant %d was live and is now signaled, %s", pid, strings.TrimSpace(string(raw)))
			wantOutcome, wantReport := "failed", "執行失敗"
			if mode == "transient" {
				wantOutcome, wantReport = "interrupted", "已中斷"
			}
			var outcome string
			if err := database.QueryRow("SELECT outcome FROM room_jobs WHERE id = ?", id).Scan(&outcome); err != nil || outcome != wantOutcome {
				t.Errorf("Room outcome: got %q want %q (err %v)", outcome, wantOutcome, err)
			}
			for range 2 {
				if err := database.DeliverRoomReports(); err != nil {
					t.Fatal(err)
				}
			}
			reports, err := database.ListQueuedMessages(pm.ID)
			if err != nil || len(reports) != 1 || !strings.Contains(reports[0].Content, wantReport) || reports[0].SourceSessionID != s.ID {
				t.Errorf("PM report: %+v %v", reports, err)
			}
			finish := func(c *wsClient, question map[string]any, sessionID string) {
				t.Helper()
				c.send(t, map[string]any{"type": "question_answer", "request_id": question["question"].(map[string]any)["request_id"], "answers": []map[string]any{
					{"question_id": "choice", "selected": []string{"Yes"}}, {"question_id": "secret", "text": "synthetic-only"},
				}})
				waitFor(t, "successor turn finalized", func() bool { return !taskIsActive(sessionID) })
			}
			check := func() *db.Session {
				t.Helper()
				cur, err := database.GetSession(s.ID)
				if err != nil || cur.CodexMode != db.CodexModeQuestions || cur.AgentSessionID != "thr_plan_new_1" {
					t.Fatalf("thread or mode changed: %+v %v", cur, err)
				}
				return cur
			}
			if mode == "transient" {
				if cur := check(); !strings.Contains(string(raw), fmt.Sprintf("opened %d", pid)) || cur.LastErrorText != "" || cur.CodexCleanupPending {
					t.Fatal("transient denial did not yield exit proof")
				}
				b.send(t, runNow)
				finish(b, b.await(t, "queued turn resumed", func(m map[string]any) bool {
					return m["type"] == "question_request" && m["question"].(map[string]any)["request_id"] != first
				}), s.ID)
				if starts, _ := readTrace(); starts != 2 {
					t.Fatalf("expected a successor after confirmed cleanup, got %d starts", starts)
				}
				if count, err := database.CountQueuedMessages(s.ID); err != nil || count != 0 {
					t.Fatalf("queue did not advance: %d %v", count, err)
				}
				return
			}
			cur := check()
			if !cur.CodexCleanupPending {
				t.Fatal("real Job fault did not leave the pre-launch exit-proof record")
			}
			wantSavedText := codexCleanupMessage
			if mode == "unsaved-diagnostic" {
				wantSavedText = ""
			}
			if cur.LastErrorText != wantSavedText {
				t.Fatalf("unexpected saved diagnostic: %q", cur.LastErrorText)
			}
			a.await(t, "owner received recovery instructions", func(m map[string]any) bool { return m["type"] == "error" && m["content"] == codexCleanupMessage })
			a.await(t, "in-flight RunNow rejected", func(m map[string]any) bool { return m["type"] == "error" && m["code"] == "cleanup_unconfirmed" })
			mustBlock := func(c *wsClient) {
				t.Helper()
				for _, msg := range []map[string]any{
					{"type": "input", "request_id": "blocked", "data": "must not start"},
					runNow,
					{"type": "set_codex_mode", "request_id": "switch", "mode": "exec"},
					{"type": "reset_context"},
				} {
					isBlocked := func(m map[string]any) bool {
						return m["code"] == "cleanup_unconfirmed" && m["content"] == codexCleanupMessage
					}
					before := c.count(isBlocked)
					c.send(t, msg)
					c.barrier(t)
					if c.count(isBlocked) != before+1 {
						t.Fatalf("did not block %v", msg)
					}
				}
			}
			mustBlock(b)
			wake := dialClient(t, dial(s.ID, "")+"?fixture_source=room_wake")
			wake.await(t, "room reset fixture connected", isType("sync"))
			wake.send(t, map[string]any{"type": "reset_context", "require_idle": true, "room_id": room.ID, "pm_session_id": pm.ID})
			wake.await(t, "room reset also held", func(m map[string]any) bool { return m["code"] == "cleanup_unconfirmed" })
			_ = a.conn.Close()
			reconnected := dialClient(t, dial(s.ID, ""))
			reconnected.await(t, "reconnected owner received guidance", func(m map[string]any) bool { return m["code"] == "cleanup_unconfirmed" })
			mustBlock(reconnected)
			var seq int
			var schema, dbPath string
			if err := database.QueryRow("PRAGMA database_list").Scan(&seq, &schema, &dbPath); err != nil || schema != "main" {
				t.Fatalf("fixture DB path: %v", err)
			}
			reopened, err := db.Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			codexCleanupFailures.Delete(s.ID)
			reconnect := dialClient(t, serveShareTestDB(t, reopened)(s.ID, ""))
			if sync := reconnect.await(t, "reopened history", isType("sync")); len(sync["messages"].([]any)) == 0 {
				t.Fatal("isolated history not readable")
			}
			reconnect.await(t, "reopened owner received guidance", func(m map[string]any) bool { return m["code"] == "cleanup_unconfirmed" })
			mustBlock(reconnect)
			if starts, _ := readTrace(); starts != 1 {
				t.Fatalf("blocked session started %d children, want 1", starts)
			}
			check()
			queued, err := database.ListQueuedMessages(s.ID)
			if err != nil || len(queued) != 1 || queued[0].ID != queue[0].ID {
				t.Fatalf("original queue changed: %+v %v", queued, err)
			}
			fresh := create(db.CodexModeQuestions)
			c := dialClient(t, dial(fresh.ID, ""))
			c.send(t, map[string]any{"type": "input", "request_id": "fresh", "data": "unrelated synthetic turn"})
			finish(c, c.await(t, "separate session proceeds", isType("question_request")), fresh.ID)
			if starts, _ := readTrace(); starts != 2 {
				t.Fatalf("other session failed independently: %d starts", starts)
			}
			t.Log("permanent gate held on existing, reconnected and reopened-DB WS; original mode/thread/queue preserved; zero successor starts")
		})
	}
}
