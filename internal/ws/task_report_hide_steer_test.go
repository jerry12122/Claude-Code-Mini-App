package ws

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/cursor"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type fakeCursor struct{}

func (fakeCursor) Name() string { return agent.TypeCursor }

func (fakeCursor) Run(ctx context.Context, opts agent.RunOptions, cb agent.EventCallback) error {
	if strings.Contains(opts.Prompt, "noreply") {
		<-ctx.Done()
		return ctx.Err()
	}
	cb(agent.Event{Type: agent.EventDelta, Text: "ok:" + opts.Prompt})
	cb(agent.Event{Type: agent.EventDone})
	return nil
}

func TestNotifyTaskPromptHidesReportBody(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/notify.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("pm", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	m, err := database.AddTaskReportMessage(s.ID, "任務結果：很長的結論", db.TaskReportAuthorPref+"room", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := notifyTaskPrompt(database, s.ID, m.ID, "任務結果：很長的結論\n請回使用者或再派工"); got != "任務結果" {
		t.Fatalf("got %q", got)
	}
	if got := notifyTaskPrompt(database, s.ID, 0, "一般提問"); got != "一般提問" {
		t.Fatalf("一般提示不該改寫: %q", got)
	}
	if got := accountSwitchResend(database, s.ID, m.ID, "任務結果：很長的結論\n請回使用者或再派工"); got != "請讀前面的任務結果，回覆使用者或再派工" {
		t.Fatalf("接手重送不該只帶短句: %q", got)
	}
}

func TestTaskReportHiddenFromOwnerAndGuest(t *testing.T) {
	database, dial := startShareServer(t)
	room, pm := setupTaskRoom(t, database)
	if err := database.AddMessage(pm, "user", "任務結果：舊回報", db.TaskReportAuthorPref+room.ID); err != nil {
		t.Fatal(err)
	}
	if err := database.AddMessage(pm, "claude", "已看過", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnqueueMessage(pm, "任務結果：排隊中", db.TaskReportAuthorPref+room.ID); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(pm, true); err != nil {
		t.Fatal(err)
	}

	owner := dialClient(t, dial(pm, ""))
	sync := owner.await(t, "owner sync", isType("sync"))
	assertNoTaskReportVisible(t, sync)
	if sync["task_report_waiting"] != true {
		t.Fatalf("暫停佇列應提示有任務結果: %v", sync["task_report_waiting"])
	}

	_, ga := newShare(t, database, pm, db.ShareRoleViewer, db.ShareModeLive, "訪客", time.Hour)
	guest := dialClient(t, dial(pm, ga.Guest.Token))
	gsync := guest.await(t, "guest sync", isType("sync"))
	assertNoTaskReportVisible(t, gsync)
	if gsync["task_report_waiting"] == true {
		t.Fatal("訪客不該看到任務結果等待提示")
	}

	all, err := database.ListMessages(pm)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range all {
		if db.IsTaskReportAuthor(m.Author) {
			found = true
		}
	}
	if !found {
		t.Fatal("資料庫仍應保留舊回報")
	}
}

func TestIdleTaskReportStartsTurnAndStaysHidden(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	start := parseTaskResultAt(task.ResultAt, time.Now())
	if got := FlushDueTaskReports(database, start.Add(2*time.Second)); len(got) != 0 {
		t.Fatalf("未滿 3 秒不該送: %v", got)
	}
	if got := FlushDueTaskReports(database, start.Add(3*time.Second)); len(got) != 1 || got[0] != pm {
		t.Fatalf("閒置應叫醒總管: %v", got)
	}

	client := dialClient(t, wsURL(pm))
	sync := client.await(t, "sync", isType("sync"))
	assertNoTaskReportVisible(t, sync)
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "manager replied", func() bool {
		return !taskIsActive(pm) && strings.Contains(lastReply(database, pm), "結論甲")
	})
	if client.count(func(m map[string]any) bool {
		author, _ := m["author"].(string)
		content, _ := m["content"].(string)
		return m["type"] == "user_message" && (db.IsTaskReportAuthor(author) || strings.Contains(content, "任務結果"))
	}) != 0 {
		t.Fatal("即時畫面不該出現任務回報")
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil || !fresh.Reported {
		t.Fatalf("閒置送出後應已回報: %+v %v", fresh, err)
	}
}

func TestBusyManagerSteersTaskReportOnce(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "ordersteer 先做長回合"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })

	first := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	second := saveActiveResult(t, database, room.ID, "任務乙", "結論乙")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id IN (?, ?)`, old, first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("插話不該走喚醒佇列: %v", got)
	}
	waitFor(t, "both reported", func() bool {
		a, err1 := database.GetTask(first.ID)
		b, err2 := database.GetTask(second.ID)
		return err1 == nil && err2 == nil && a.Reported && b.Reported
	})
	if queueLen(database, pm) != 0 {
		t.Fatalf("插話後不該留在佇列: %d", queueLen(database, pm))
	}
	if !taskIsActive(pm) {
		t.Fatal("插話不該中斷原本這一輪")
	}
	waitFor(t, "steer applied", func() bool {
		return strings.Contains(latestClaudeContent(database, pm), "結論甲") && strings.Contains(latestClaudeContent(database, pm), "結論乙")
	})
	if n := countHiddenReports(t, database, pm); n != 1 {
		t.Fatalf("合併回報應只寫一列: %d", n)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("已回報不該再送: %v", got)
	}
	if client.count(func(m map[string]any) bool {
		return m["type"] == "user_message" && (m["kind"] == "steer" || db.IsTaskReportAuthor(fmtString(m["author"])))
	}) != 0 {
		t.Fatal("插話回報不該出現插話標籤或使用者泡泡")
	}
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "stopped", func() bool { return !taskIsActive(pm) })
}

func TestAwaitingConfirmDoesNotInterruptThenDeliversOnce(t *testing.T) {
	database, wsURL := startTestServer(t)
	_, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "needperm"})
	waitFor(t, "awaiting confirm", func() bool {
		s, _ := database.GetSession(pm)
		return s != nil && s.PendingDenials != "" && !taskIsActive(pm)
	})

	roomID, err := database.RoomForPM(pm)
	if err != nil {
		t.Fatal(err)
	}
	task := saveActiveResult(t, database, roomID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("等授權時不該送: %v", got)
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil || fresh.Reported {
		t.Fatalf("等授權期間應留在未回報: %+v %v", fresh, err)
	}
	s, _ := database.GetSession(pm)
	if s == nil || s.PendingDenials == "" {
		t.Fatal("回報不該打斷授權")
	}

	client.send(t, map[string]any{"type": "set_mode", "mode": "acceptEdits"})
	waitFor(t, "idle after allow", func() bool {
		s, _ := database.GetSession(pm)
		return s != nil && s.PendingDenials == "" && s.Status == db.SessionStatusIdle && !taskIsActive(pm)
	})
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("授權完成後應送出: %v", got)
	}
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "report delivered", func() bool {
		got, err := database.GetTask(task.ID)
		return err == nil && got.Reported && strings.Contains(lastReply(database, pm), "結論甲")
	})
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("只該送一次: %v", got)
	}
}

func TestFailedSteerKeepsReportUnreported(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "failsteer 先做"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	_ = FlushDueTaskReports(database, time.Now())
	waitFor(t, "steer failed", func() bool {
		got, err := database.GetTask(task.ID)
		return err == nil && !got.Reported && countHiddenReports(t, database, pm) == 0
	})
	waitFor(t, "turn ended", func() bool { return !taskIsActive(pm) })
	// failsteer 失敗後沒送 Done，狀態可能仍停在 running；正式 runner 結束會回到 idle。
	if err := database.UpdateSessionStatus(pm, db.SessionStatusIdle); err != nil {
		t.Fatal(err)
	}
	client.send(t, map[string]any{"type": "queue_resume"})
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("失敗後應再送: %v", got)
	}
}

func TestCursorManagerWaitsUntilIdle(t *testing.T) {
	agent.Register(agent.TypeCursor, func() agent.Runner { return fakeCursor{} })
	t.Cleanup(func() {
		agent.Register(agent.TypeCursor, func() agent.Runner { return &cursor.Runner{} })
	})
	database, wsURL := startTestServer(t)
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureTaskRoomManager(database, room.ID); err != nil {
		t.Fatal(err)
	}
	cursorPM, err := database.CreateSession("Cursor總管", "", t.TempDir(), "default", agent.TypeCursor, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	members := []db.RoomMember{{SessionID: cursorPM.ID, Role: db.RoomRolePM}}
	if err := database.UpdateRoom(room.ID, nil, &members); err != nil {
		t.Fatal(err)
	}

	client := dialClient(t, wsURL(cursorPM.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "noreply 先忙"})
	waitFor(t, "cursor busy", func() bool { return taskIsActive(cursorPM.ID) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("Cursor 執行中不該送: %v", got)
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil || fresh.Reported || queueLen(database, cursorPM.ID) != 0 {
		t.Fatalf("應留在資料庫: %+v queue=%d %v", fresh, queueLen(database, cursorPM.ID), err)
	}

	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "cursor idle", func() bool { return !taskIsActive(cursorPM.ID) })
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "cursor unpaused", func() bool {
		paused, err := database.QueuePaused(cursorPM.ID)
		held, herr := database.TaskReportHeld(cursorPM.ID)
		return err == nil && herr == nil && !paused && !held
	})
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != cursorPM.ID {
		t.Fatalf("閒置後應送到 Cursor 總管: %v", got)
	}
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "cursor saw report", func() bool {
		return strings.Contains(lastReply(database, cursorPM.ID), "結論甲")
	})
	syncClient := dialClient(t, wsURL(cursorPM.ID))
	assertNoTaskReportVisible(t, syncClient.await(t, "sync", isType("sync")))
}

func TestPausedQueueShowsWaitingWithoutReportBody(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	if err := database.SetQueuePaused(pm, true); err != nil {
		t.Fatal(err)
	}
	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("暫停時不該叫醒: %v", got)
	}
	client := dialClient(t, wsURL(pm))
	sync := client.await(t, "sync", isType("sync"))
	assertNoTaskReportVisible(t, sync)
	if sync["queue_paused"] != true || sync["task_report_waiting"] != true {
		t.Fatalf("應顯示等待且暫停: paused=%v waiting=%v", sync["queue_paused"], sync["task_report_waiting"])
	}
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "resumed report", func() bool {
		return strings.Contains(lastReply(database, pm), "結論甲")
	})
}

func TestStopBeforeSteerReplayUnmarksReport(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "latereplay 先做長回合"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	_ = FlushDueTaskReports(database, time.Now())
	waitFor(t, "acked but unread", func() bool {
		got, err := database.GetTask(task.ID)
		rows, rowErr := database.ListMessageReportStamps(pm)
		return err == nil && rowErr == nil && got.Reported && len(rows) == 1
	})

	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "stopped unread", func() bool { return !taskIsActive(pm) })
	fresh, err := database.GetTask(task.ID)
	if err != nil || fresh.Reported {
		t.Fatalf("還沒讀到就停止應改回未回報: %+v %v", fresh, err)
	}
	held, err := database.TaskReportHeld(pm)
	if err != nil || !held {
		t.Fatalf("停止後應擋住自動重送: %v %v", held, err)
	}
	sync := dialClient(t, wsURL(pm)).await(t, "sync after stop", isType("sync"))
	assertNoTaskReportVisible(t, sync)
	if sync["task_report_waiting"] != true {
		t.Fatalf("擋住時應提示有任務結果: %v", sync["task_report_waiting"])
	}

	if err := RecoverUnconfirmedTaskReports(database); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetTask(task.ID)
	if err != nil || got.Reported {
		t.Fatalf("重開後仍應未回報: %+v %v", got, err)
	}
}

func TestImmediateCLIFailureShowsContinueAndResends(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	task := saveActiveResult(t, database, room.ID, "任務甲", "failnow hang")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("應叫醒總管: %v", got)
	}

	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "failnow held", func() bool {
		got, err := database.GetTask(task.ID)
		held, herr := database.TaskReportHeld(pm)
		return err == nil && herr == nil && !got.Reported && held && !taskIsActive(pm)
	})
	sync := dialClient(t, wsURL(pm)).await(t, "sync after fail", isType("sync"))
	assertNoTaskReportVisible(t, sync)
	if sync["task_report_waiting"] != true {
		t.Fatalf("立即失敗後應讓繼續出現: waiting=%v", sync["task_report_waiting"])
	}

	SetTaskKick(func() {
		_ = FlushDueTaskReports(database, time.Now())
	})
	t.Cleanup(func() { SetTaskKick(nil) })
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "continue resent report", func() bool {
		held, err := database.TaskReportHeld(pm)
		got, gerr := database.GetTask(task.ID)
		return err == nil && gerr == nil && !held && (got.Reported || queueLen(database, pm) > 0)
	})
	syncAfter := dialClient(t, wsURL(pm)).await(t, "sync after continue", isType("sync"))
	if syncAfter["task_report_waiting"] == true && queueLen(database, pm) == 0 {
		t.Fatalf("繼續後不該繼續顯示等待: %v", syncAfter["task_report_waiting"])
	}
}

func TestSteerMarkAfterTurnEndUnmarksReport(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "latereplay 先做長回合"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })

	entered := make(chan struct{})
	release := make(chan struct{})
	setTaskReportSteerAfterRead(func(sessionID string) {
		if sessionID != pm {
			return
		}
		close(entered)
		<-release
	})
	t.Cleanup(func() { setTaskReportSteerAfterRead(nil) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	_ = FlushDueTaskReports(database, time.Now())
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("插話沒有讀到 stamps")
	}

	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "stopped before mark", func() bool { return !taskIsActive(pm) })
	close(release)
	waitFor(t, "unmarked after late mark", func() bool {
		got, err := database.GetTask(task.ID)
		held, herr := database.TaskReportHeld(pm)
		_, steering := taskReportSteering.Load(pm)
		return err == nil && herr == nil && !got.Reported && held && !steering
	})
}

func TestSteerReplayKeepsReportAfterStop(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "ordersteer 先做長回合"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	_ = FlushDueTaskReports(database, time.Now())
	waitFor(t, "replay cleared stamps", func() bool {
		got, err := database.GetTask(task.ID)
		rows, rowErr := database.ListMessageReportStamps(pm)
		return err == nil && rowErr == nil && got.Reported && len(rows) == 0
	})
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "stopped after replay", func() bool { return !taskIsActive(pm) })
	fresh, err := database.GetTask(task.ID)
	if err != nil || !fresh.Reported {
		t.Fatalf("已讀到就不該重送: %+v %v", fresh, err)
	}
}

func TestUserInputResumesWhenOnlyTaskReportsQueued(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "noreply 先忙"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "stopped", func() bool { return !taskIsActive(pm) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
		t.Fatalf("暫停時不該叫醒: %v", got)
	}
	if queueLen(database, pm) != 1 {
		t.Fatalf("停止後回報應留在暫停佇列: %d", queueLen(database, pm))
	}

	client.send(t, map[string]any{"type": "input", "data": "請繼續", "request_id": "after-stop"})
	waitFor(t, "user input ran with report", func() bool {
		paused, err := database.QueuePaused(pm)
		return err == nil && !paused && strings.Contains(lastReply(database, pm), "請繼續")
	})
}

func TestRecoverSteerReportRetriesAfterRestart(t *testing.T) {
	database, _ := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	stamps := []db.TaskReportStamp{{ID: task.ID, Revision: task.Revision, ResultAt: task.ResultAt}}
	raw, err := json.Marshal(stamps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.AddTaskReportMessage(pm, "任務結果：結論甲", db.TaskReportAuthorPref+room.ID, string(raw)); err != nil {
		t.Fatal(err)
	}
	if err := RecoverUnconfirmedTaskReports(database); err != nil {
		t.Fatal(err)
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil || fresh.Reported {
		t.Fatalf("重開後應保持未回報: %+v %v", fresh, err)
	}
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("重開後應再送: %v", got)
	}
}

func TestFailToStartDoesNotDeadlockOnHold(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	if _, err := database.Exec(`UPDATE sessions SET agent_type = ? WHERE id = ?`, "norunner", pm); err != nil {
		t.Fatal(err)
	}
	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("應叫醒總管: %v", got)
	}
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "failToStart held", func() bool {
		got, err := database.GetTask(task.ID)
		held, herr := database.TaskReportHeld(pm)
		return err == nil && herr == nil && !got.Reported && held && !taskIsActive(pm)
	})

	done := make(chan struct{})
	go func() {
		BroadcastQueue(database, pm)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("failToStart 之後 BroadcastQueue 卡住")
	}

	client.send(t, map[string]any{"type": "input", "data": "還能送", "request_id": "after-fail-start"})
	client.await(t, "input accepted", func(m map[string]any) bool {
		return m["type"] == "input_accepted" && m["request_id"] == "after-fail-start"
	})
}

func TestRunNowAfterUnreadSteerResendsWithoutContinue(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "latereplay 先做長回合"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pm) })

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	_ = FlushDueTaskReports(database, time.Now())
	waitFor(t, "acked but unread", func() bool {
		got, err := database.GetTask(task.ID)
		rows, rowErr := database.ListMessageReportStamps(pm)
		return err == nil && rowErr == nil && got.Reported && len(rows) == 1
	})

	queued, err := database.EnqueueMessage(pm, "立刻改做這則", "")
	if err != nil {
		t.Fatal(err)
	}
	SetTaskKick(func() {
		_ = FlushDueTaskReports(database, time.Now())
	})
	t.Cleanup(func() { SetTaskKick(nil) })

	started := time.Now()
	client.send(t, map[string]any{"type": "queue_run_now", "id": queued.ID})
	waitFor(t, "run now switched", func() bool {
		return strings.Contains(lastReply(database, pm), "立刻改做這則") || strings.Contains(strings.Join(userMessages(database, pm), "\n"), "立刻改做這則")
	})
	if time.Since(started) > 5*time.Second {
		t.Fatalf("立刻執行等太久: %s", time.Since(started))
	}
	waitFor(t, "run now turn done", func() bool { return !taskIsActive(pm) })
	waitFor(t, "report resent without continue", func() bool {
		got, err := database.GetTask(task.ID)
		held, herr := database.TaskReportHeld(pm)
		paused, perr := database.QueuePaused(pm)
		return err == nil && herr == nil && perr == nil && !held && !paused && (got.Reported || queueLen(database, pm) > 0 || strings.Contains(lastReply(database, pm), "結論甲"))
	})
}

func TestIdleTaskReportDoesNotFlashWaiting(t *testing.T) {
	database, wsURL := startTestServer(t)
	room, pm := setupTaskRoom(t, database)
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))

	task := saveActiveResult(t, database, room.ID, "任務甲", "結論甲")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("閒置應叫醒總管: %v", got)
	}
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "idle report delivered", func() bool {
		got, err := database.GetTask(task.ID)
		return err == nil && (got.Reported || strings.Contains(lastReply(database, pm), "結論甲"))
	})
	if client.count(func(m map[string]any) bool {
		return m["type"] == "queue_update" && m["task_report_waiting"] == true
	}) != 0 {
		t.Fatal("閒置送出回報時不該閃出等待提示")
	}
}

func setupTaskRoom(t *testing.T, database *db.DB) (*db.Room, string) {
	t.Helper()
	room, err := database.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	pm, err := EnsureTaskRoomManager(database, room.ID)
	if err != nil {
		t.Fatal(err)
	}
	return room, pm
}

func assertNoTaskReportVisible(t *testing.T, sync map[string]any) {
	t.Helper()
	messages, _ := sync["messages"].([]any)
	if messages == nil {
		if raw, ok := sync["messages"].(string); ok {
			_ = json.Unmarshal([]byte(raw), &messages)
		}
	}
	for _, item := range messages {
		row, _ := item.(map[string]any)
		if db.IsTaskReportAuthor(fmtString(row["author"])) {
			t.Fatalf("sync 歷史不該露出回報: %v", row)
		}
		if fmtString(row["role"]) == "user" && strings.Contains(fmtString(row["content"]), "任務結果") {
			t.Fatalf("sync 歷史不該露出回報內容: %v", row)
		}
	}
	queue, _ := sync["queue"].([]any)
	for _, item := range queue {
		row, _ := item.(map[string]any)
		if db.IsTaskReportAuthor(fmtString(row["author"])) || strings.Contains(fmtString(row["content"]), "任務結果") {
			t.Fatalf("sync 佇列不該露出回報: %v", row)
		}
	}
}

func countHiddenReports(t *testing.T, database *db.DB, sessionID string) int {
	t.Helper()
	msgs, err := database.ListMessages(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range msgs {
		if db.IsTaskReportAuthor(m.Author) {
			n++
		}
	}
	return n
}

func fmtString(v any) string {
	s, _ := v.(string)
	return s
}

func latestClaudeContent(database *db.DB, sessionID string) string {
	msgs, _ := database.ListMessages(sessionID)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "claude" {
			return msgs[i].Content
		}
	}
	return ""
}
