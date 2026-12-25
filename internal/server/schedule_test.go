package server

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func TestRunSchedules(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/schedules.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	s, err := database.CreateSession("排程", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sc, err := database.CreateSchedule(db.Schedule{SessionID: s.ID, Prompt: "看 PR", Kind: "interval", IntervalMinutes: 15,
		Enabled: true, NextRunAt: db.ScheduleTime(now.AddDate(0, 0, -3))})
	if err != nil {
		t.Fatal(err)
	}
	rt := roomRuntime{db: database}
	var calls int
	outcome := scheduleOutcome{started: true}
	var runErr error
	tick := func(at time.Time) db.Schedule {
		t.Helper()
		rt.runSchedules(context.Background(), at, func(context.Context, db.Schedule) (scheduleOutcome, error) {
			calls++
			return outcome, runErr
		})
		got, err := database.GetSchedule(sc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return *got
	}

	// 漏了三天只補一次，下次時間從現在起算。
	got := tick(now)
	if calls != 1 || got.PendingSince == "" || got.NextRunAt != db.ScheduleTime(now.Add(15*time.Minute)) {
		t.Fatalf("calls=%d %+v", calls, got)
	}

	// 上一次還沒跑完：跳過，不再送。
	if err := database.UpdateSessionStatus(s.ID, db.SessionStatusAwaitingConfirm); err != nil {
		t.Fatal(err)
	}
	got = tick(now.Add(16 * time.Minute))
	if calls != 1 || !strings.HasPrefix(got.LastResult, "跳過") || got.FailCount != 0 {
		t.Fatalf("calls=%d %+v", calls, got)
	}

	// 回到閒置且沒有錯誤：結算為成功。
	if err := database.UpdateSessionStatus(s.ID, db.SessionStatusIdle); err != nil {
		t.Fatal(err)
	}
	if got = tick(now.Add(17 * time.Minute)); got.PendingSince != "" || got.LastResult != "成功" {
		t.Fatalf("%+v", got)
	}

	// 跳過不算失敗。
	outcome = scheduleOutcome{reason: "佇列還有訊息"}
	if got = tick(now.Add(40 * time.Minute)); got.FailCount != 0 || got.LastResult != "跳過：佇列還有訊息" {
		t.Fatalf("%+v", got)
	}

	// 回合出錯與喚醒失敗都算失敗；連三次停用。
	outcome = scheduleOutcome{started: true}
	at := now.Add(60 * time.Minute)
	tick(at)
	// 直接寫錯誤時間：SetSessionLastError 記的是真實時間，和這裡的假時鐘對不上。
	if _, err := database.Exec(`UPDATE sessions SET last_error_text = ?, last_error_at = ? WHERE id = ?`,
		"額度用完", at.Add(time.Second).UTC().Format(time.DateTime), s.ID); err != nil {
		t.Fatal(err)
	}
	if got = tick(at.Add(time.Minute)); got.FailCount != 1 || !strings.Contains(got.LastResult, "額度用完") {
		t.Fatalf("%+v", got)
	}
	runErr = errors.New("連不上")
	tick(at.Add(20 * time.Minute))
	got = tick(at.Add(40 * time.Minute))
	if got.FailCount != 3 || got.Enabled {
		t.Fatalf("%+v", got)
	}
}
