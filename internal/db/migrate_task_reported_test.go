package db

import (
	"database/sql"
	"strconv"
	"testing"
)

func TestMigrateTaskReportedMarksExistingResults(t *testing.T) {
	path := t.TempDir() + "/upgrade.db"
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	room, err := d.CreateRoom("任務空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SetRoomMode(room.ID, RoomModeTasks, `{"work_dir":"/tmp"}`); err != nil {
		t.Fatal(err)
	}
	done, err := d.CreateTask(Task{RoomID: room.ID, Title: "舊任務", Goal: "舊", AgentType: "claude", WorkDir: "/tmp", Phase: "done"})
	if err != nil {
		t.Fatal(err)
	}
	open, err := d.CreateTask(Task{RoomID: room.ID, Title: "未完成", Goal: "新", AgentType: "claude", WorkDir: "/tmp", Phase: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	d.Close()

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE tasks SET result_text = '舊結論', result_at = '2026-12-01 00:00:00' WHERE id = ?`, done.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`ALTER TABLE tasks DROP COLUMN reported`); err != nil {
		t.Fatal(err)
	}
	version := 0
	for i, m := range migrations {
		if m.name == "task_reported" {
			version = i
			break
		}
	}
	if version == 0 {
		t.Fatal("找不到 task_reported migration")
	}
	if _, err := raw.Exec(`PRAGMA user_version = ` + strconv.Itoa(version)); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	got, err := upgraded.GetTask(done.ID)
	if err != nil || !got.Reported || got.ResultText != "舊結論" {
		t.Fatalf("舊結果應標成已回報：%+v %v", got, err)
	}
	fresh, err := upgraded.GetTask(open.ID)
	if err != nil || fresh.Reported {
		t.Fatalf("沒有結論的任務應保持未回報：%+v %v", fresh, err)
	}
}
