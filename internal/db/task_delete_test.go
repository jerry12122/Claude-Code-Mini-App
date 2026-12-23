package db

import "testing"

func TestDeleteTaskClearsParentAndSession(t *testing.T) {
	d, err := Open(t.TempDir() + "/delete.db")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	room, err := d.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	session, err := d.CreateSession("claude 1", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := d.CreateTask(Task{RoomID: room.ID, SessionID: session.ID, Title: "父", Phase: "done"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AddTaskMember(parent.ID, session.ID, "claude", ""); err != nil {
		t.Fatal(err)
	}
	child, err := d.CreateTask(Task{RoomID: room.ID, ParentID: parent.ID, Title: "子", Phase: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteTask(parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.GetTask(parent.ID); err != ErrTaskNotFound {
		t.Fatalf("父任務應刪除，got %v", err)
	}
	got, err := d.GetTask(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != "" {
		t.Fatalf("子任務 parent_id 應清空，got %q", got.ParentID)
	}
	members, err := d.ListTaskMembers(parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 0 {
		t.Fatalf("成員紀錄應刪除：%v", members)
	}
}
