package ws

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type codexModeSpyRunner struct {
	calls     atomic.Int32
	planCalls atomic.Int32
	block     chan struct{}
	ready     chan struct{}
	once      sync.Once
}

func (*codexModeSpyRunner) Name() string { return "codex-mode-spy" }
func (r *codexModeSpyRunner) Run(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) error {
	if opts.ExtraArgs[agent.ArgCodexMode] == "questions" {
		r.planCalls.Add(1)
	}
	r.calls.Add(1)
	cb(agent.Event{Type: agent.EventStreamStart})
	if r.ready != nil {
		r.once.Do(func() { close(r.ready) })
	}
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	cb(agent.Event{Type: agent.EventDelta, Text: "exec-ok"})
	cb(agent.Event{Type: agent.EventDone})
	return nil
}

func sessionCodexModeJSON(t *testing.T, s *db.Session) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	v, _ := m["codex_mode"].(string)
	return v
}

func TestCodexModeWSOwnerSwitchAndGuards(t *testing.T) {
	database, dial := startShareServer(t)
	s, err := database.CreateSessionWithInstruction("codex-ws", "", t.TempDir(), "default", agent.TypeCodex, nil, "agent", "", "keep-inst")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateModel(s.ID, "gpt-5.2-codex"); err != nil {
		t.Fatal(err)
	}
	if err := database.UpdateEffort(s.ID, "medium"); err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(s.ID, "user", "keep-history", ""); err != nil {
		t.Fatal(err)
	}

	_, ga := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯訪客", time.Hour)
	owner := dialClient(t, dial(s.ID, ""))
	editor := dialClient(t, dial(s.ID, ga.Guest.Token))

	ownerSync := owner.await(t, "owner sync", isType("sync"))
	if ownerSync["codex_mode"] != "exec" {
		t.Fatalf("owner initial sync codex_mode=%v want exec", ownerSync["codex_mode"])
	}
	editorSync := editor.await(t, "editor sync", isType("sync"))
	if editorSync["codex_mode"] != "exec" {
		t.Fatalf("editor initial sync codex_mode=%v want exec", editorSync["codex_mode"])
	}

	// 1. 無效值不可靜默正規化為 exec
	for _, bad := range []string{"plan", "", "EXEC", "default"} {
		beforeChanges := owner.count(isType("codex_mode_changed"))
		owner.send(t, map[string]any{"type": "set_codex_mode", "mode": bad})
		errMsg := owner.await(t, "invalid "+bad, isType("error"))
		if errMsg["code"] != "invalid" {
			t.Fatalf("invalid %q expected code=invalid, got %+v", bad, errMsg)
		}
		if owner.count(isType("codex_mode_changed")) != beforeChanges {
			t.Fatalf("invalid %q broadcast codex_mode_changed", bad)
		}
		owner.mu.Lock()
		owner.msgs = nil
		owner.mu.Unlock()
	}

	// 2. Editor guest 不可切換
	editor.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	forbidden := editor.await(t, "editor forbidden", isType("error"))
	if forbidden["code"] != "forbidden" {
		t.Fatalf("editor expected forbidden, got %+v", forbidden)
	}
	cur, _ := database.GetSession(s.ID)
	if sessionCodexModeJSON(t, cur) != "exec" {
		t.Fatalf("editor 嘗試切換不應改動 DB：%s", sessionCodexModeJSON(t, cur))
	}

	// 3. 擁有者於完全閒置時切到 questions -> 成功且廣播，保留設定與歷史
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	changedOwner := owner.await(t, "owner codex_mode_changed", isType("codex_mode_changed"))
	changedEditor := editor.await(t, "editor codex_mode_changed", isType("codex_mode_changed"))
	if changedOwner["value"] != "questions" || changedEditor["value"] != "questions" {
		t.Fatalf("unexpected broadcast: owner=%+v editor=%+v", changedOwner, changedEditor)
	}
	cur, _ = database.GetSession(s.ID)
	if sessionCodexModeJSON(t, cur) != "questions" || cur.Model != "gpt-5.2-codex" || cur.Effort != "medium" || cur.SystemInstruction != "keep-inst" || cur.AgentSessionID != "" {
		t.Fatalf("切換後保留資料異常：%+v", cur)
	}

	// 重連 sync 應投影 questions
	reconn := dialClient(t, dial(s.ID, ""))
	reconnSync := reconn.await(t, "reconnect sync", isType("sync"))
	if reconnSync["codex_mode"] != "questions" {
		t.Fatalf("reconnect sync codex_mode=%v want questions", reconnSync["codex_mode"])
	}

	// 4. DB 寫入失敗：不可發出假成功廣播，狀態維持 questions
	if _, err := database.Exec(`CREATE TRIGGER fail_codex_mode BEFORE UPDATE OF codex_mode ON sessions BEGIN SELECT RAISE(ABORT, 'forced db err'); END;`); err != nil {
		t.Fatal(err)
	}
	beforeBroadcasts := editor.count(isType("codex_mode_changed"))
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "exec"})
	dbErr := owner.await(t, "db failure error", isType("error"))
	if dbErr["code"] != "failed" {
		t.Fatalf("DB failure expected code=failed, got %+v", dbErr)
	}
	editor.barrier(t)
	if editor.count(isType("codex_mode_changed")) != beforeBroadcasts {
		t.Fatal("DB 失敗時絕不可發出 codex_mode_changed 假成功廣播")
	}
	cur, _ = database.GetSession(s.ID)
	if sessionCodexModeJSON(t, cur) != "questions" {
		t.Fatalf("DB 失敗應維持 questions，got=%s", sessionCodexModeJSON(t, cur))
	}
	if _, err := database.Exec(`DROP TRIGGER fail_codex_mode;`); err != nil {
		t.Fatal(err)
	}

	// 5. 無 thread 時 questions -> exec 可直接切換成功
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "exec"})
	backOwner := owner.await(t, "questions->exec no thread", func(m map[string]any) bool {
		return m["type"] == "codex_mode_changed" && m["value"] == "exec"
	})
	if backOwner["value"] != "exec" {
		t.Fatalf("no-thread questions->exec failed: %+v", backOwner)
	}

	// 6. 缺少 Default setter 的 runner 仍須明確拒絕，且不可寫 DB 或廣播。
	orig, err := agent.NewRunner(agent.TypeCodex)
	if err != nil {
		t.Fatal(err)
	}
	agent.Register(agent.TypeCodex, func() agent.Runner { return &codexModeSpyRunner{} })
	t.Cleanup(func() { agent.Register(agent.TypeCodex, func() agent.Runner { return orig }) })
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	owner.await(t, "set questions again", func(m map[string]any) bool {
		return m["type"] == "codex_mode_changed" && m["value"] == "questions"
	})
	editor.barrier(t)
	if err := database.UpdateAgentSessionID(s.ID, "existing-thread-1"); err != nil {
		t.Fatal(err)
	}
	beforeB := editor.count(isType("codex_mode_changed"))
	owner.mu.Lock()
	owner.msgs = nil
	owner.mu.Unlock()
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "exec"})
	unsup := owner.await(t, "existing-thread unsupported", isType("error"))
	if unsup["code"] != "unsupported" {
		t.Fatalf("existing-thread questions->exec expected code=unsupported, got %+v", unsup)
	}
	editor.barrier(t)
	if editor.count(isType("codex_mode_changed")) != beforeB {
		t.Fatal("existing-thread 拒絕切換時不可廣播 codex_mode_changed")
	}
	cur, _ = database.GetSession(s.ID)
	if sessionCodexModeJSON(t, cur) != "questions" || cur.AgentSessionID != "existing-thread-1" {
		t.Fatalf("existing-thread 被拒絕後狀態或 thread 被改動：%+v", cur)
	}
}

func TestCodexModeWSRejectsNonCodexAndAutomation(t *testing.T) {
	// 非 Codex 拒絕
	database, dial := startShareServer(t)
	claudeSess, err := database.CreateSession("claude-s", "", t.TempDir(), "default", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	owner := dialClient(t, dial(claudeSess.ID, ""))
	owner.await(t, "claude sync", isType("sync"))
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	nonCodexErr := owner.await(t, "non-codex invalid", isType("error"))
	if nonCodexErr["code"] != "invalid" {
		t.Fatalf("non-codex expected code=invalid, got %+v", nonCodexErr)
	}

	// Viewer guest 同樣被拒
	csViewer, err := database.CreateSession("codex-viewer", "", t.TempDir(), "default", agent.TypeCodex, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	_, gaViewer := newShare(t, database, csViewer.ID, db.ShareRoleViewer, db.ShareModeLive, "觀眾", time.Hour)
	viewer := dialClient(t, dial(csViewer.ID, gaViewer.Guest.Token))
	viewer.await(t, "viewer sync", isType("sync"))
	viewer.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	vErr := viewer.await(t, "viewer error", isType("error"))
	if vErr["content"] == "" {
		t.Fatalf("viewer expected error, got %+v", vErr)
	}
	gotViewer, _ := database.GetSession(csViewer.ID)
	if sessionCodexModeJSON(t, gotViewer) != "exec" {
		t.Fatalf("viewer 不可改變模式: %s", sessionCodexModeJSON(t, gotViewer))
	}

	// MCP 與 roomWake 連線拒絕 set_codex_mode
	for _, local := range []string{"mcp_agent", "room_wake"} {
		t.Run(local, func(t *testing.T) {
			db2, wsURL := startFlaggedServer(t, local)
			cs, err := db2.CreateSession("codex-"+local, "", t.TempDir(), "default", agent.TypeCodex, nil, "agent")
			if err != nil {
				t.Fatal(err)
			}
			c := dialClient(t, wsURL(cs.ID))
			c.await(t, "sync", isType("sync"))
			c.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
			errMsg := c.await(t, "forbidden "+local, isType("error"))
			if errMsg["code"] != "forbidden" {
				t.Fatalf("%s expected code=forbidden, got %+v", local, errMsg)
			}
			got, _ := db2.GetSession(cs.ID)
			if sessionCodexModeJSON(t, got) != "exec" {
				t.Fatalf("%s 不可改變模式: %s", local, sessionCodexModeJSON(t, got))
			}
		})
	}
}

func TestCodexModeWSBusyQueuePendingAndRunNowGuards(t *testing.T) {
	orig, err := agent.NewRunner(agent.TypeCodex)
	if err != nil {
		t.Fatal(err)
	}
	spy := &codexModeSpyRunner{block: make(chan struct{}), ready: make(chan struct{})}
	agent.Register(agent.TypeCodex, func() agent.Runner { return spy })
	t.Cleanup(func() {
		closeIfOpen := func(ch chan struct{}) {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
		closeIfOpen(spy.block)
		agent.Register(agent.TypeCodex, func() agent.Runner { return orig })
	})

	database, dial := startShareServer(t)
	s, err := database.CreateSession("codex-busy", "", t.TempDir(), "default", agent.TypeCodex, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "sync", isType("sync"))

	// 1. 任務進行中 -> busy 拒絕
	owner.send(t, map[string]any{"type": "input", "data": "long-task"})
	select {
	case <-spy.ready:
	case <-time.After(3 * time.Second):
		t.Fatal("spy runner did not start")
	}
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	busyErr := owner.await(t, "active task busy", isType("error"))
	if busyErr["code"] != "busy" {
		t.Fatalf("active task expected code=busy, got %+v", busyErr)
	}

	// 清理執行中任務
	close(spy.block)
	waitFor(t, "task finished", func() bool {
		cur, _ := database.GetSession(s.ID)
		return !taskIsActive(s.ID) && cur.Status == db.SessionStatusIdle
	})

	// 2. 佇列非空（即使 idle 且暫停）-> busy 拒絕
	if _, err := database.EnqueueMessage(s.ID, "queued-item", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(s.ID, true); err != nil {
		t.Fatal(err)
	}
	owner.mu.Lock()
	owner.msgs = nil
	owner.mu.Unlock()
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	qBusy := owner.await(t, "queue non-empty busy", isType("error"))
	if qBusy["code"] != "busy" {
		t.Fatalf("non-empty queue expected code=busy, got %+v", qBusy)
	}
	if err := database.ClearQueuedMessages(s.ID); err != nil {
		t.Fatal(err)
	}

	// 3. Pending question / shell / denial -> busy 拒絕
	pendingQuestions.Lock()
	pendingQuestions.m[s.ID] = &pendingQuestion{RequestID: "q-pending"}
	pendingQuestions.Unlock()
	owner.mu.Lock()
	owner.msgs = nil
	owner.mu.Unlock()
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	pBusy := owner.await(t, "pending question busy", isType("error"))
	if pBusy["code"] != "busy" {
		t.Fatalf("pending question expected code=busy, got %+v", pBusy)
	}
	pendingQuestions.Lock()
	delete(pendingQuestions.m, s.ID)
	pendingQuestions.Unlock()

	if err := database.UpdateShellPending(s.ID, `{"cmd":"ls"}`); err != nil {
		t.Fatal(err)
	}
	owner.mu.Lock()
	owner.msgs = nil
	owner.mu.Unlock()
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	sBusy := owner.await(t, "pending shell busy", isType("error"))
	if sBusy["code"] != "busy" {
		t.Fatalf("pending shell expected code=busy, got %+v", sBusy)
	}
	_ = database.UpdateShellPending(s.ID, "")

	// 4. 未完成的 RunNow 收尾 (runNowFinishing) -> busy 拒絕
	finishing := make(chan struct{})
	runNowFinishing.Store(s.ID, (<-chan struct{})(finishing))
	t.Cleanup(func() {
		select {
		case <-finishing:
		default:
			close(finishing)
		}
		runNowFinishing.Delete(s.ID)
	})
	owner.mu.Lock()
	owner.msgs = nil
	owner.mu.Unlock()
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	rnBusy := owner.await(t, "runNow finishing busy", isType("error"))
	if rnBusy["code"] != "busy" {
		t.Fatalf("unfinished RunNow expected code=busy, got %+v", rnBusy)
	}
	close(finishing)
	runNowFinishing.Delete(s.ID)

	// 最終確認 mode 依然保持 exec
	cur, _ := database.GetSession(s.ID)
	if sessionCodexModeJSON(t, cur) != "exec" {
		t.Fatalf("busy rejections should preserve exec, got=%s", sessionCodexModeJSON(t, cur))
	}
}

func TestCodexQuestionsDispatchRejectedBeforeProvider(t *testing.T) {
	orig, err := agent.NewRunner(agent.TypeCodex)
	if err != nil {
		t.Fatal(err)
	}
	spy := &codexModeSpyRunner{}
	agent.Register(agent.TypeCodex, func() agent.Runner { return spy })
	t.Cleanup(func() { agent.Register(agent.TypeCodex, func() agent.Runner { return orig }) })

	database, dial := startShareServer(t)
	s, err := database.CreateSession("codex-q-gate", "", t.TempDir(), "default", agent.TypeCodex, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	owner := dialClient(t, dial(s.ID, ""))
	owner.await(t, "sync", isType("sync"))

	// 切換至 questions 模式
	owner.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	owner.await(t, "switched to questions", func(m map[string]any) bool {
		return m["type"] == "codex_mode_changed" && m["value"] == "questions"
	})

	// Owner 可執行後，原「owner 暫時封閉」反例移至 MCP 自動來源。
	autoDB, autoDial := startFlaggedServer(t, "mcp_agent")
	autoSession, err := autoDB.CreateSessionRecord(db.Session{Name: "MCP Plan guard", AgentType: agent.TypeCodex, CodexMode: db.CodexModeQuestions})
	if err != nil {
		t.Fatal(err)
	}
	mcp := dialClient(t, autoDial(autoSession.ID))
	mcp.await(t, "MCP sync", isType("sync"))
	mcp.send(t, map[string]any{"type": "input", "data": "MCP Plan request", "request_id": "req-q-1"})
	rej := mcp.await(t, "MCP input_rejected", isType("input_rejected"))
	if rej["request_id"] != "req-q-1" || rej["code"] != "unsupported" {
		t.Fatalf("MCP receipt input was not rejected: %+v", rej)
	}
	mcp.send(t, map[string]any{"type": "input", "data": "MCP legacy request"})
	if got := mcp.await(t, "MCP error", isType("error")); got["code"] != "unsupported" {
		t.Fatal(got)
	}
	mcp.send(t, map[string]any{"type": "question_answer", "request_id": "known-question", "answers": []map[string]any{{"text": "guess"}}})
	mcp.await(t, "MCP question_error", isType("question_error"))
	if n, err := autoDB.CountQueuedMessages(autoSession.ID); err != nil || n != 0 {
		t.Fatalf("MCP wrote queue=%d, err=%v", n, err)
	}
	if accepted, err := autoDB.InputAccepted(autoSession.ID, "owner", "req-q-1", "MCP Plan request", "", nil); err != nil || accepted {
		t.Fatalf("MCP wrote input receipt: %t, %v", accepted, err)
	}

	// Editor 訪客送出 input 同樣被拒，零 provider
	_, ga := newShare(t, database, s.ID, db.ShareRoleEditor, db.ShareModeLive, "編輯", time.Hour)
	editor := dialClient(t, dial(s.ID, ga.Guest.Token))
	editor.await(t, "editor sync", isType("sync"))
	editor.send(t, map[string]any{"type": "input", "data": "guest try", "request_id": "req-guest"})
	gRej := editor.await(t, "guest input_rejected", isType("input_rejected"))
	if gRej["code"] != "unsupported" {
		t.Fatalf("guest expected unsupported, got %+v", gRej)
	}

	if spy.calls.Load() != 0 {
		t.Fatalf("questions 模式未實作前絕不可呼叫 provider，calls=%d", spy.calls.Load())
	}
	msgs, _ := database.ListMessages(s.ID)
	if len(msgs) != 0 {
		t.Fatalf("被拒請求不該建立訊息歷史：%+v", msgs)
	}

	// Room wake / pre-queued job 觸發 room_drain 與 RunNow：不得提升訊息、不得跑 provider、不得重複回報
	if _, err := database.EnqueueMessage(s.ID, "room-job-work", "room-job:99"); err != nil {
		t.Fatal(err)
	}
	owner.send(t, map[string]any{"type": "queue_resume"})
	drainErr := owner.await(t, "drain unsupported error", isType("error"))
	if drainErr["code"] != "unsupported" {
		t.Fatalf("drain in questions expected code=unsupported, got %+v", drainErr)
	}
	qItems, _ := database.ListQueuedMessages(s.ID)
	if len(qItems) != 1 {
		t.Fatalf("queued item should remain unpromoted: %+v", qItems)
	}
	owner.mu.Lock()
	owner.msgs = nil
	owner.mu.Unlock()
	owner.send(t, map[string]any{"type": "queue_run_now", "id": qItems[0].ID})
	rnErr := owner.await(t, "runNow unsupported error", isType("error"))
	if rnErr["code"] != "unsupported" {
		t.Fatalf("runNow in questions expected code=unsupported, got %+v", rnErr)
	}
	if spy.calls.Load() != 0 {
		t.Fatalf("drain/runNow in questions 不可啟動 provider，calls=%d", spy.calls.Load())
	}
	msgs, _ = database.ListMessages(s.ID)
	if len(msgs) != 0 {
		t.Fatalf("drain/runNow 被拒不可提升 queued message 到歷史：%+v", msgs)
	}

	// 普通 exec 模式仍正常執行
	sExec, err := database.CreateSession("codex-exec-ok", "", t.TempDir(), "default", agent.TypeCodex, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	execOwner := dialClient(t, dial(sExec.ID, ""))
	execOwner.await(t, "exec sync", isType("sync"))
	execOwner.send(t, map[string]any{"type": "input", "data": "run exec", "request_id": "req-exec-1"})
	acc := execOwner.await(t, "exec accepted", isType("input_accepted"))
	if acc["request_id"] != "req-exec-1" {
		t.Fatalf("unexpected input_accepted: %+v", acc)
	}
	waitFor(t, "exec spy called once", func() bool { return spy.calls.Load() == 1 })
	waitFor(t, "exec task settled", func() bool { return !taskIsActive(sExec.ID) })
}

func TestCodexModeWSRoomWakeBlockedAndConcurrentRace(t *testing.T) {
	orig, err := agent.NewRunner(agent.TypeCodex)
	if err != nil {
		t.Fatal(err)
	}
	spy := &codexModeSpyRunner{block: make(chan struct{}, 1)}
	defer close(spy.block)
	agent.Register(agent.TypeCodex, func() agent.Runner { return spy })
	t.Cleanup(func() { agent.Register(agent.TypeCodex, func() agent.Runner { return orig }) })

	// 1. room_wake 喚醒 questions 模式會話：不得執行 provider、不得提升 queued job
	dbRoom, roomURL := startFlaggedServer(t, "room_wake")
	rs, err := dbRoom.CreateSessionRecord(db.Session{
		Name: "room-codex-q", AgentType: agent.TypeCodex, CodexMode: db.CodexModeQuestions,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbRoom.EnqueueMessage(rs.ID, "room job", "room-job:42"); err != nil {
		t.Fatal(err)
	}
	wakeConn := dialClient(t, roomURL(rs.ID))
	wakeConn.await(t, "wake sync", isType("sync"))
	wakeConn.send(t, map[string]any{"type": "room_drain"})
	wakeConn.await(t, "room_drained", isType("room_drained"))
	wakeConn.send(t, map[string]any{"type": "question_answer", "request_id": "known-question", "answers": []map[string]any{{"text": "guess"}}})
	wakeConn.await(t, "room wake question_error", isType("question_error"))
	errEvt := wakeConn.await(t, "wake unsupported error", isType("error"))
	if errEvt["code"] != "unsupported" {
		t.Fatalf("room_wake drain in questions expected unsupported, got %+v", errEvt)
	}
	if spy.calls.Load() != 0 {
		t.Fatalf("room_wake 不可在 questions 啟動 provider，calls=%d", spy.calls.Load())
	}
	msgs, _ := dbRoom.ListMessages(rs.ID)
	if len(msgs) != 0 {
		t.Fatalf("room_wake 被拒不可提升 queued message：%+v", msgs)
	}

	// 2. 並發 set_codex_mode 與 Dispatch 競爭（在 -race 下驗證無資料競爭與互斥一致）
	database, dial := startShareServer(t)
	s, err := database.CreateSession("codex-race", "", t.TempDir(), "default", agent.TypeCodex, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	c1 := dialClient(t, dial(s.ID, ""))
	c2 := dialClient(t, dial(s.ID, ""))
	c1.await(t, "c1 sync", isType("sync"))
	c2.await(t, "c2 sync", isType("sync"))

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		c1.send(t, map[string]any{"type": "set_codex_mode", "mode": "questions"})
	}()
	go func() {
		defer wg.Done()
		c2.send(t, map[string]any{"type": "input", "data": "race-input", "request_id": "req-race"})
	}()
	wg.Wait()
	c1.barrier(t)
	c2.barrier(t)
	spy.block <- struct{}{}
	waitFor(t, "race settled", func() bool { return !taskIsActive(s.ID) })
	cur, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if spy.calls.Load() != 1 || (cur.CodexMode == db.CodexModeQuestions) != (spy.planCalls.Load() == 1) {
		t.Fatalf("競爭輸入須只啟動一輪且使用已提交的模式：mode=%s calls=%d Plan=%d", cur.CodexMode, spy.calls.Load(), spy.planCalls.Load())
	}
}
