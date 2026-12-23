package db

import "testing"

func TestTaskReportHandoffAndDelete(t *testing.T) {
	d := roomTestDB(t)
	oldPM := roomSession(t, d, "舊總管", "claude")
	newPM := roomSession(t, d, "新總管", "claude")
	room, err := d.CreateRoom("任務空間", []RoomMember{{oldPM.ID, RoomRolePM, 0}, {newPM.ID, RoomRoleWorker, 0}})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetRoomMode(room.ID, RoomModeTasks, `{"work_dir":"/tmp"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.EnqueueMessage(oldPM.ID, "任務結果：結論", TaskReportAuthorPref+room.ID); err != nil {
		t.Fatal(err)
	}
	members := []RoomMember{{oldPM.ID, RoomRoleWorker, 0}, {newPM.ID, RoomRolePM, 0}}
	if err := d.UpdateRoom(room.ID, nil, &members, oldPM.ID); err != nil {
		t.Fatal(err)
	}
	left, err := d.ListQueuedMessages(oldPM.ID)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := d.ListQueuedMessages(newPM.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 || len(moved) != 1 || moved[0].Author != TaskReportAuthorPref+room.ID {
		t.Fatalf("換總管應移交任務回報 left=%v moved=%v", left, moved)
	}
	if RoomMessageAuthor(moved[0].Author) != "任務回報" {
		t.Fatalf("作者顯示 = %q", RoomMessageAuthor(moved[0].Author))
	}
	if err := d.DeleteRoom(room.ID); err != nil {
		t.Fatal(err)
	}
	after, err := d.ListQueuedMessages(newPM.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("刪空間後不該留下任務回報：%v", after)
	}
	wake, err := d.TaskManagersToWake()
	if err != nil {
		t.Fatal(err)
	}
	if len(wake) != 0 {
		t.Fatalf("刪空間後不該叫醒舊總管：%v", wake)
	}
}
