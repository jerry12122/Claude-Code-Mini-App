package ws

import (
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

func TestFlushDueReportsDoesNotBlockOtherRooms(t *testing.T) {
	database, wsURL := startTestServer(t)
	roomA, err := database.CreateRoom("空間A", nil)
	if err != nil {
		t.Fatal(err)
	}
	roomB, err := database.CreateRoom("空間B", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(roomA.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": t.TempDir()})); err != nil {
		t.Fatal(err)
	}
	dirB := t.TempDir()
	if err := database.SetRoomMode(roomB.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": dirB})); err != nil {
		t.Fatal(err)
	}
	pmA, err := EnsureTaskRoomManager(database, roomA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureTaskRoomManager(database, roomB.ID); err != nil {
		t.Fatal(err)
	}

	client := dialClient(t, wsURL(pmA))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "holdsteer 先做 A"})
	waitFor(t, "manager running", func() bool { return taskIsActive(pmA) })
	client.send(t, map[string]any{"type": "steer", "data": "卡住的插話", "request_id": "steer-block"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if dl := dispatchLock(pmA); dl.TryLock() {
			dl.Unlock()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if dl := dispatchLock(pmA); !dl.TryLock() {
		t.Fatal("插話等待時仍拿著 dispatchLock")
	} else {
		dl.Unlock()
	}

	taskB, err := database.CreateTask(db.Task{
		RoomID: roomB.ID, Title: "B任務", Goal: "B任務", AgentType: "claude",
		WorkDir: dirB, Phase: taskrules.PhaseQueued,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []*db.Task, 1)
	go func() {
		_ = FlushDueTaskReports(database, time.Now())
		_, _ = ScheduleTasks(database)
		got, _ := database.GetTask(taskB.ID)
		done <- []*db.Task{got}
	}()
	select {
	case got := <-done:
		if len(got) != 1 || got[0] == nil || got[0].Phase != taskrules.PhaseActive {
			t.Fatalf("別的空間任務應照常開始: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("排程被卡住的總管擋住")
	}
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "manager stopped", func() bool { return !taskIsActive(pmA) })
}

func TestUnconfirmedTaskReportIsRedelivered(t *testing.T) {
	database, wsURL := startTestServer(t)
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
	task := saveActiveResult(t, database, room.ID, "noreply 任務", "noreply hang")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("應叫醒總管: %v", got)
	}
	fresh, err := database.GetTask(task.ID)
	if err != nil || !fresh.Reported {
		t.Fatalf("交出後應先標已回報: %+v %v", fresh, err)
	}

	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "manager reading report", func() bool { return taskIsActive(pm) })
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "manager stopped", func() bool { return !taskIsActive(pm) })

	waitFor(t, "report unmarked", func() bool {
		got, err := database.GetTask(task.ID)
		return err == nil && !got.Reported
	})

	for i := 0; i < 3; i++ {
		if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
			t.Fatalf("停止後不該自動再送: %v", got)
		}
		if taskIsActive(pm) {
			t.Fatal("停止後總管不該自己開始")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if paused, err := database.QueuePaused(pm); err != nil || !paused {
		t.Fatalf("空佇列停止後應保持暫停: %v %v", paused, err)
	}

	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "hold cleared", func() bool {
		held, err := database.TaskReportHeld(pm)
		return err == nil && !held
	})
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 || got[0] != pm {
		t.Fatalf("按繼續後未確認的結果應再送: %v", got)
	}
}

func TestImmediateCLIFailureTriesTaskReportOnce(t *testing.T) {
	database, wsURL := startTestServer(t)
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
	task := saveActiveResult(t, database, room.ID, "failnow 任務", "failnow hang")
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
	waitFor(t, "report unmarked after fail", func() bool {
		got, err := database.GetTask(task.ID)
		return err == nil && !got.Reported && !taskIsActive(pm)
	})
	firstUsers := userMessages(database, pm)
	for i := 0; i < 3; i++ {
		if got := FlushDueTaskReports(database, time.Now()); len(got) != 0 {
			t.Fatalf("啟動即失敗後不該自動再送: %v", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := userMessages(database, pm); len(got) != len(firstUsers) {
		t.Fatalf("失敗後不該再寫入回報訊息: before=%d after=%d", len(firstUsers), len(got))
	}
}

func TestTwoQueuedTaskReportsKeepOwnStamps(t *testing.T) {
	database, wsURL := startTestServer(t)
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
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "holdsteer 先忙"})
	waitFor(t, "manager busy", func() bool { return taskIsActive(pm) })

	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	first := saveActiveResult(t, database, room.ID, "noreply 第一批", "noreply first")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, first.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 {
		t.Fatalf("第一批應入列: %v", got)
	}
	second := saveActiveResult(t, database, room.ID, "noreply 第二批", "noreply second")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, second.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 {
		t.Fatalf("第二批應入列: %v", got)
	}
	if queueLen(database, pm) != 2 {
		t.Fatalf("兩批回報都應留在佇列: %d", queueLen(database, pm))
	}

	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "manager stopped", func() bool { return !taskIsActive(pm) })
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "first report running", func() bool { return taskIsActive(pm) })
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "first report stopped", func() bool { return !taskIsActive(pm) })
	waitFor(t, "first unmarked", func() bool {
		got, err := database.GetTask(first.ID)
		return err == nil && !got.Reported
	})
	still, err := database.GetTask(second.ID)
	if err != nil || !still.Reported {
		t.Fatalf("第二批還在佇列，不該被第一批清掉: %+v %v", still, err)
	}
}

func TestRecoverUnconfirmedTaskReport(t *testing.T) {
	database, wsURL := startTestServer(t)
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
	task := saveActiveResult(t, database, room.ID, "noreply 任務", "noreply hang")
	old := time.Now().UTC().Add(-10 * time.Second).Format("2006-01-02 15:04:05")
	if _, err := database.Exec(`UPDATE tasks SET result_at = ? WHERE id = ?`, old, task.ID); err != nil {
		t.Fatal(err)
	}
	if got := FlushDueTaskReports(database, time.Now()); len(got) != 1 {
		t.Fatalf("應叫醒總管: %v", got)
	}
	client := dialClient(t, wsURL(pm))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "queue_resume"})
	waitFor(t, "manager reading report", func() bool { return taskIsActive(pm) })
	fresh, err := database.GetTask(task.ID)
	if err != nil || !fresh.Reported {
		t.Fatalf("讀取中應仍標已回報: %+v %v", fresh, err)
	}
	if err := RecoverUnconfirmedTaskReports(database); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetTask(task.ID)
	if err != nil || got.Reported {
		t.Fatalf("重開後未確認的結果應改回未回報: %+v %v", got, err)
	}
	client.send(t, map[string]any{"type": "interrupt"})
}

func TestSteerStdinClosedAfterStartGoesToQueue(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "closedsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "關管線的插話", "request_id": "steer-closed"})
	client.await(t, "queued after closed stdin", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["request_id"] == "steer-closed" && m["value"] == "queue"
	})
	waitFor(t, "queued once", func() bool { return queueLen(database, s.ID) == 1 })
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == "關管線的插話" {
			t.Fatal("stdin 已關閉後不該留下已插話列")
		}
	}
	client.send(t, map[string]any{"type": "interrupt"})
}

func TestSteerRejectedAfterStartGoesToQueue(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "rejectsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "被拒絕的插話", "request_id": "steer-reject"})
	client.await(t, "queued after reject", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["request_id"] == "steer-reject" && m["value"] == "queue"
	})
	waitFor(t, "queued once", func() bool { return queueLen(database, s.ID) == 1 })
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == "被拒絕的插話" {
			t.Fatal("明確拒絕後不該留下已插話列")
		}
	}
	client.send(t, map[string]any{"type": "interrupt"})
}

func TestSteerRejectedRequestIDRetryGetsReply(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "holdsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "壞附件", "request_id": "steer-bad", "attachment_ids": []string{"missing-attachment"}})
	client.await(t, "first reject", func(m map[string]any) bool {
		return (m["type"] == "input_rejected" || m["type"] == "error") && m["request_id"] == "steer-bad"
	})
	client.send(t, map[string]any{"type": "steer", "data": "壞附件", "request_id": "steer-bad", "attachment_ids": []string{"missing-attachment"}})
	client.await(t, "retry reject", func(m map[string]any) bool {
		return (m["type"] == "input_rejected" || m["type"] == "error") && m["request_id"] == "steer-bad"
	})
	client.send(t, map[string]any{"type": "interrupt"})
}

func TestSteerKeepsOrderOnSameConnection(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "ordersteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "第一則插話", "request_id": "steer-1"})
	client.send(t, map[string]any{"type": "steer", "data": "第二則插話", "request_id": "steer-2"})
	client.await(t, "first ack", func(m map[string]any) bool {
		return m["type"] == "input_accepted" && m["request_id"] == "steer-1"
	})
	client.await(t, "second ack", func(m map[string]any) bool {
		return m["type"] == "input_accepted" && m["request_id"] == "steer-2"
	})
	waitFor(t, "both steers stored", func() bool {
		msgs, err := database.ListMessages(s.ID)
		if err != nil {
			return false
		}
		n := 0
		for _, m := range msgs {
			if m.Role == "user" && m.Kind == db.MessageKindSteer {
				n++
			}
		}
		return n == 2
	})
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var steers []string
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer {
			steers = append(steers, m.Content)
		}
	}
	if len(steers) != 2 || steers[0] != "第一則插話" || steers[1] != "第二則插話" {
		t.Fatalf("同一連線插話順序不對: %v", steers)
	}
	client.send(t, map[string]any{"type": "interrupt"})
}

func TestStopEmptyQueueKeepsPausedWhenSteerFallsBack(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "holdsteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "stopped", func() bool { return !taskIsActive(s.ID) })
	if paused, err := database.QueuePaused(s.ID); err != nil || !paused {
		t.Fatalf("空佇列停止後應暫停: %v %v", paused, err)
	}
	client.send(t, map[string]any{"type": "steer", "data": "停止後才到的插話", "request_id": "steer-late"})
	client.await(t, "queued", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["request_id"] == "steer-late" && m["value"] == "queue"
	})
	waitFor(t, "queued", func() bool { return queueLen(database, s.ID) == 1 })
	if paused, err := database.QueuePaused(s.ID); err != nil || !paused {
		t.Fatalf("插話改排隊不該清掉暫停: %v %v", paused, err)
	}
	if taskIsActive(s.ID) {
		t.Fatal("停止後不該因為改排隊又自己開始")
	}
}

func TestSteerRequestIDRetryCountsOnce(t *testing.T) {
	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "blocksteer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "改做 B", "request_id": "steer-once"})
	client.await(t, "first ack", func(m map[string]any) bool {
		return m["type"] == "input_accepted" && m["request_id"] == "steer-once"
	})
	client.send(t, map[string]any{"type": "steer", "data": "改做 B", "request_id": "steer-once"})
	client.await(t, "retry ack", func(m map[string]any) bool {
		return m["type"] == "input_accepted" && m["request_id"] == "steer-once"
	})
	waitFor(t, "turn done", func() bool { return !taskIsActive(s.ID) })
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == "改做 B" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("同一個 request_id 只能出現一次，got %d", n)
	}
}

func TestSteerTimeoutBeforeWriteWithdrawsOnce(t *testing.T) {
	old := steerAckTimeout
	steerAckTimeout = 150 * time.Millisecond
	t.Cleanup(func() { steerAckTimeout = old })

	database, wsURL := startTestServer(t)
	s, err := database.CreateSession("steer", "", t.TempDir(), "bypassPermissions", agent.TypeClaude, nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	client := dialClient(t, wsURL(s.ID))
	client.await(t, "sync", isType("sync"))
	client.send(t, map[string]any{"type": "input", "data": "lateststeer 先做 A"})
	waitFor(t, "turn running", func() bool { return taskIsActive(s.ID) })
	client.send(t, map[string]any{"type": "steer", "data": "逾時插話", "request_id": "steer-timeout"})
	client.await(t, "queued after timeout", func(m map[string]any) bool {
		return m["type"] == "steer_result" && m["request_id"] == "steer-timeout" && m["value"] == "queue"
	})
	waitFor(t, "queued once", func() bool { return queueLen(database, s.ID) == 1 })
	time.Sleep(2200 * time.Millisecond)
	msgs, err := database.ListMessages(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	steerN := 0
	for _, m := range msgs {
		if m.Role == "user" && m.Kind == db.MessageKindSteer && m.Content == "逾時插話" {
			steerN++
		}
	}
	if steerN != 0 {
		t.Fatalf("逾時撤回後不該留下插話列: %d", steerN)
	}
	if queueLen(database, s.ID) != 1 {
		t.Fatalf("逾時後應只排一次，queue=%d", queueLen(database, s.ID))
	}
	client.send(t, map[string]any{"type": "interrupt"})
	waitFor(t, "lateststeer ended", func() bool { return !taskIsActive(s.ID) })
}
