package db

import (
	"testing"
	"time"
)

func scheduleFixture(t *testing.T) (*DB, *Session) {
	t.Helper()
	database, err := Open(t.TempDir() + "/schedule.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	s, err := database.CreateSession("排程", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	return database, s
}

var scheduleNow = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

func addSchedule(t *testing.T, database *DB, sessionID, kind string, next time.Time) int64 {
	t.Helper()
	s, err := database.CreateSchedule(Schedule{SessionID: sessionID, Prompt: "看 PR", Kind: kind,
		TimeOfDay: "09:00", Weekdays: []int{1, 5}, Enabled: true, NextRunAt: ScheduleTime(next)})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

// 漏掉三天只補一次；認領後同一次不會再出現（含重啟後重讀）。
func TestClaimDueSchedulesRunsAtMostOnce(t *testing.T) {
	database, s := scheduleFixture(t)
	daily := addSchedule(t, database, s.ID, "daily", scheduleNow.AddDate(0, 0, -3))
	once := addSchedule(t, database, s.ID, "once", scheduleNow)
	addSchedule(t, database, s.ID, "daily", scheduleNow.Add(time.Minute)) // 還沒到
	next := func(sc Schedule) (time.Time, bool) {
		return scheduleNow.AddDate(0, 0, 1), sc.Kind != "once"
	}
	due, err := database.ClaimDueSchedules(scheduleNow, next)
	if err != nil || len(due) != 2 {
		t.Fatalf("due=%v err=%v", due, err)
	}
	if again, err := database.ClaimDueSchedules(scheduleNow, next); err != nil || len(again) != 0 {
		t.Fatalf("重複認領 %v err=%v", again, err)
	}
	got, _ := database.GetSchedule(daily)
	if got.NextRunAt != ScheduleTime(scheduleNow.AddDate(0, 0, 1)) || !got.Enabled || len(got.Weekdays) != 2 {
		t.Fatalf("daily=%+v", got)
	}
	if got, _ = database.GetSchedule(once); got.Enabled || got.NextRunAt != "" {
		t.Fatalf("單次認領後應停用：%+v", got)
	}
}

func TestScheduleFailuresDisableAfterThree(t *testing.T) {
	database, s := scheduleFixture(t)
	id := addSchedule(t, database, s.ID, "daily", scheduleNow)
	finish := func(errText string) *Schedule {
		t.Helper()
		if err := database.StartScheduleRun(id, scheduleNow); err != nil {
			t.Fatal(err)
		}
		if err := database.FinishScheduleRun(id, errText); err != nil {
			t.Fatal(err)
		}
		got, _ := database.GetSchedule(id)
		return got
	}
	finish("壞了")
	finish("壞了")
	if got := finish(""); got.FailCount != 0 || got.PendingSince != "" {
		t.Fatalf("成功要歸零：%+v", got)
	}
	finish("壞了")
	finish("壞了")
	if err := database.SkipScheduleRun(id, scheduleNow, "會話忙碌"); err != nil {
		t.Fatal(err)
	}
	if got, _ := database.GetSchedule(id); got.FailCount != 2 || !got.Enabled || got.LastResult != "跳過：會話忙碌" {
		t.Fatalf("跳過不算失敗：%+v", got)
	}
	if got := finish("壞了"); got.Enabled || got.FailCount != 3 {
		t.Fatalf("連三次失敗要停用：%+v", got)
	}
}

func TestDeleteSessionRemovesSchedules(t *testing.T) {
	database, s := scheduleFixture(t)
	addSchedule(t, database, s.ID, "daily", scheduleNow)
	if err := database.DeleteSession(s.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := database.ListSchedules(); err != nil || len(list) != 0 {
		t.Fatalf("list=%v err=%v", list, err)
	}
}

// 使用者按停止：不算成功也不算失敗。
func TestInterruptedScheduleRunKeepsFailCount(t *testing.T) {
	database, s := scheduleFixture(t)
	id := addSchedule(t, database, s.ID, "daily", scheduleNow)
	for _, errText := range []string{"壞了", "壞了"} {
		if err := database.FinishScheduleRun(id, errText); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.StartScheduleRun(id, scheduleNow); err != nil {
		t.Fatal(err)
	}
	if err := database.InterruptScheduleRuns(s.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := database.GetSchedule(id)
	if got.FailCount != 2 || got.PendingSince != "" || got.LastResult != "已中斷" || !got.Enabled {
		t.Fatalf("%+v", got)
	}
}
