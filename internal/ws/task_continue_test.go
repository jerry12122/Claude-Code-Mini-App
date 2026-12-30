package ws

import (
	"errors"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

func TestContinueRoomTask(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/continue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	dir := t.TempDir()
	room, err := database.CreateRoom("主題空間", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.SetRoomMode(room.ID, db.RoomModeTasks, taskDefaultsJSON(t, map[string]string{"work_dir": dir})); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureTaskRoomManager(database, room.ID); err != nil {
		t.Fatal(err)
	}
	add := func(title, phase, result, perm string, started bool) *db.Task {
		t.Helper()
		session, err := database.CreateSession(title, "", dir, perm, "claude", nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		if started {
			if err := database.AddMessage(session.ID, "user", "先前的對話", ""); err != nil {
				t.Fatal(err)
			}
		}
		task, err := database.CreateTask(db.Task{
			RoomID: room.ID, SessionID: session.ID, Title: title, Goal: title + "的目標", AgentType: "claude",
			WorkDir: dir, Phase: phase, ResultText: result,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
			t.Fatal(err)
		}
		return task
	}
	messages := func(task *db.Task) []string {
		t.Helper()
		items, err := database.ListQueuedMessages(task.SessionID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, item := range items {
			out = append(out, item.Content)
		}
		return out
	}

	for _, phase := range []string{taskrules.PhaseActive, taskrules.PhaseDone, taskrules.PhaseStopped} {
		task := add("已回報-"+phase, phase, "舊結論", "default", true)
		got, err := ContinueRoomTask(database, room.ID, task.ID, "補測試")
		if err != nil {
			t.Fatal(err)
		}
		if got.Phase != taskrules.PhaseQueued || got.ResultText != "" || got.SessionID != task.SessionID {
			t.Fatalf("%s 應沿用原對話重新排隊：%+v", phase, got)
		}
		if m := messages(task); len(m) != 1 || m[0] != "補測試" {
			t.Fatalf("%s 只該送接續內容：%q", phase, m)
		}
	}

	// 三個都用同一個資料夾：排程一次只能放一個，且不可再補通用的「繼續」。
	wake, err := ScheduleTasks(database)
	if err != nil || len(wake) != 1 {
		t.Fatalf("同資料夾一次只能開始一個：%v %v", wake, err)
	}
	if items, err := database.ListQueuedMessages(wake[0]); err != nil || len(items) != 1 || items[0].Content != "補測試" {
		t.Fatalf("開始後不該多送訊息：%+v %v", items, err)
	}

	fresh := add("還沒開始", taskrules.PhaseQueued, "", "default", false)
	if _, err := ContinueRoomTask(database, room.ID, fresh.ID, "順便更新說明"); err != nil {
		t.Fatal(err)
	}
	if m := messages(fresh); len(m) != 1 || !strings.Contains(m[0], "還沒開始的目標") || !strings.Contains(m[0], "順便更新說明") {
		t.Fatalf("還沒開始的主題要保留目標：%q", m)
	}

	running := add("還在跑", taskrules.PhaseActive, "", "default", true)
	if got, err := ContinueRoomTask(database, room.ID, running.ID, "再加一項"); err != nil || got.Phase != taskrules.PhaseActive {
		t.Fatalf("還在跑的主題不該退回排隊：%+v %v", got, err)
	}

	strong := add("高權限", taskrules.PhaseActive, "結論", "bypassPermissions", true)
	if _, err := ContinueRoomTask(database, room.ID, strong.ID, "刪掉"); !errors.Is(err, ErrTaskContinuePerm) {
		t.Fatalf("不可借高權限主題做事：%v", err)
	}
	if got, _ := database.GetTask(strong.ID); got.Phase != taskrules.PhaseActive || got.ResultText != "結論" {
		t.Fatalf("被拒絕時不可改動主題：%+v", got)
	}
	if _, err := ContinueRoomTask(database, "別的空間", running.ID, "x"); !errors.Is(err, db.ErrTaskNotFound) {
		t.Fatalf("不可跨空間：%v", err)
	}
	if _, err := ContinueRoomTask(database, room.ID, running.ID, "  "); !errors.Is(err, ErrTaskContinueEmpty) {
		t.Fatalf("空內容應拒絕：%v", err)
	}
}
