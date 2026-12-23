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
