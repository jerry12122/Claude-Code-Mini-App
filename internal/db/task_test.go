package db

import "testing"

func TestTaskModeMigrationAndDefaults(t *testing.T) {
	d, err := Open(t.TempDir() + "/task.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if !hasTable(t, d, "tasks") || !hasTable(t, d, "task_members") {
		t.Fatal("任務資料表應存在")
	}
	room, err := d.CreateRoom("舊工作室", nil)
	if err != nil {
		t.Fatal(err)
	}
	if room.Mode != RoomModeWorkroom {
		t.Fatalf("舊工作室 mode = %q", room.Mode)
	}
	if err := d.SetRoomMode(room.ID, RoomModeTasks, `{"agent_type":"codex"}`); err != nil {
		t.Fatal(err)
	}
	got, err := d.GetRoom(room.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != RoomModeTasks || got.TaskDefaults != `{"agent_type":"codex"}` {
		t.Fatalf("mode=%q defaults=%q", got.Mode, got.TaskDefaults)
	}
}

func TestTaskRevisionCAS(t *testing.T) {
	d, err := Open(t.TempDir() + "/cas.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	room, err := d.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := d.CreateTask(Task{RoomID: room.ID, Title: "修 bug", SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.UpdateTaskPhaseCAS(task.ID, task.Revision+1, "stopped"); err != ErrTaskRevision {
		t.Fatalf("revision 不合應衝突，got %v", err)
	}
	updated, err := d.UpdateTaskPhaseCAS(task.ID, task.Revision, "stopped")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Phase != "stopped" || updated.Revision != task.Revision+1 {
		t.Fatalf("phase=%s revision=%d", updated.Phase, updated.Revision)
	}
}

func TestTaskListFIFOUsesInsertOrderWhenCreatedAtTies(t *testing.T) {
	d, err := Open(t.TempDir() + "/fifo.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	room, err := d.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	// UUID 字典序與建立順序相反時，同一秒內仍須依插入順序排隊。
	first, err := d.CreateTask(Task{ID: "ffffffff-ffff-ffff-ffff-ffffffffffff", RoomID: room.ID, Title: "先", SessionID: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.CreateTask(Task{ID: "00000000-0000-0000-0000-000000000000", RoomID: room.ID, Title: "後", SessionID: "s2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE tasks SET created_at = '2026-12-23 03:44:41' WHERE id IN (?, ?)`, first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	listed, err := d.ListAllTasks()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != first.ID || listed[1].ID != second.ID {
		t.Fatalf("FIFO 應依建立順序，got %#v", listed)
	}
}

func TestStartQueuedTaskDoesNotOverrideStop(t *testing.T) {
	d, err := Open(t.TempDir() + "/start.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	room, err := d.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := d.CreateTask(Task{RoomID: room.ID, Title: "排隊", SessionID: "s1", Phase: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SetTaskPhase(task.ID, "stopped"); err != nil {
		t.Fatal(err)
	}
	_, ok, err := d.StartQueuedTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("已停止的任務不該被排程改回 active")
	}
}

func TestStopQueuedTaskDoesNotOverrideStart(t *testing.T) {
	d, err := Open(t.TempDir() + "/stop.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	room, err := d.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	task, err := d.CreateTask(Task{RoomID: room.ID, Title: "排隊", SessionID: "s1", Phase: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := d.StartQueuedTask(task.ID); err != nil || !ok {
		t.Fatalf("應先啟動排隊任務 ok=%v err=%v", ok, err)
	}
	_, stopped, err := d.StopQueuedTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped {
		t.Fatal("已啟動的任務不該被刪除流程改回 stopped")
	}
	got, err := d.GetTask(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != "active" {
		t.Fatalf("phase=%s", got.Phase)
	}
}

func TestLatestAssistantTextPrefersResultAndIgnoresShell(t *testing.T) {
	d, err := Open(t.TempDir() + "/result.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s, err := d.CreateSession("claude 1", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO messages (session_id, role, content, result_text, status) VALUES (?, 'claude', '過程文字', '最終答案', 'done')`, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO messages (session_id, role, content, status) VALUES (?, ?, 'shell 輸出', 'done')`, s.ID, RoleShell); err != nil {
		t.Fatal(err)
	}
	got, err := d.LatestAssistantText(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got != "最終答案" {
		t.Fatalf("應取最終答案且忽略 shell，got %q", got)
	}
}

func TestTaskSessionHiddenFromVisibleSet(t *testing.T) {
	d, err := Open(t.TempDir() + "/hide.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s, err := d.CreateSession("claude 1", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetSessionTaskID(s.ID, "task-1"); err != nil {
		t.Fatal(err)
	}
	hidden, err := d.TaskSessionIDs()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := hidden[s.ID]; !ok {
		t.Fatal("任務會話應被標記")
	}
	list, err := d.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range list {
		if item.ID == s.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("內部 ListSessions 仍應看得到任務會話")
	}
}
