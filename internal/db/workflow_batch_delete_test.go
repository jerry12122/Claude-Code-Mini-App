package db

import (
	"errors"
	"testing"
)

func batchRoom(t *testing.T) (d *DB, room, pm string, targets []string, other string) {
	t.Helper()
	d = roomTestDB(t)
	p := roomSession(t, d, "PM", "claude")
	members := []RoomMember{{SessionID: p.ID, Role: RoomRolePM}}
	for _, name := range []string{"t1", "t2", "t3"} {
		s := roomSession(t, d, name, "claude")
		targets = append(targets, s.ID)
		members = append(members, RoomMember{SessionID: s.ID, Role: RoomRoleWorker})
	}
	o := roomSession(t, d, "other", "claude")
	members = append(members, RoomMember{SessionID: o.ID, Role: RoomRoleWorker})
	r, err := d.CreateRoom("room", members)
	requireRoomTestOK(t, err)
	return d, r.ID, p.ID, targets, o.ID
}

func approvedBatch(t *testing.T, d *DB, room, pm string, ids []string) string {
	t.Helper()
	key, err := SessionBatchKey(ids)
	requireRoomTestOK(t, err)
	id, _, err := d.RequestOperationApproval("delete_sessions", room, pm, key)
	requireRoomTestOK(t, err)
	requireRoomTestOK(t, d.ApproveOperation(id))
	return id
}

func countSessions(t *testing.T, d *DB, ids ...string) int {
	t.Helper()
	n := 0
	for _, id := range ids {
		var c int
		requireRoomTestOK(t, d.QueryRow("SELECT COUNT(*) FROM sessions WHERE id=?", id).Scan(&c))
		n += c
	}
	return n
}

func TestSessionBatchKeyCanonical(t *testing.T) {
	a, err := SessionBatchKey([]string{"b", "a"})
	requireRoomTestOK(t, err)
	b, err := SessionBatchKey([]string{"a", "b"})
	requireRoomTestOK(t, err)
	if a != b || a != "a,b" {
		t.Fatalf("同一批應得同一寫法：%q %q", a, b)
	}
	tooMany := make([]string, 51)
	for i := range tooMany {
		tooMany[i] = string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	for name, ids := range map[string][]string{"空": nil, "重複": {"a", "a"}, "空字串": {"a", ""}, "含逗號": {"a,b"}, "超過上限": tooMany} {
		if _, err := SessionBatchKey(ids); err == nil {
			t.Fatalf("%s 應拒絕", name)
		}
	}
}

func TestBatchDeleteOneApprovalDeletesAll(t *testing.T) {
	d, room, pm, targets, other := batchRoom(t)
	id := approvedBatch(t, d, room, pm, targets)
	requireRoomTestOK(t, d.DeleteSessionsApproved(targets, room, pm, id))
	if countSessions(t, d, targets...) != 0 {
		t.Fatal("整批沒刪乾淨")
	}
	if countSessions(t, d, pm, other) != 2 {
		t.Fatal("誤刪 PM 或名單外成員")
	}
	if err := d.DeleteSessionsApproved(targets, room, pm, id); err == nil {
		t.Fatal("批准可重放")
	}
}

func TestBatchApprovalSurvivesUnrelatedActivity(t *testing.T) {
	d, room, pm, targets, other := batchRoom(t)
	id := approvedBatch(t, d, room, pm, targets)
	requireRoomTestOK(t, d.AddMessage(other, "user", "別人的對話", ""))
	requireRoomTestOK(t, d.UpdateSessionStatus(pm, SessionStatusRunning))
	requireRoomTestOK(t, d.UpdateSessionStatus(pm, SessionStatusIdle))
	requireRoomTestOK(t, d.DeleteSessionsApproved(targets, room, pm, id))
}

// 整批任何一位有變動／不合格，都不能刪、不能耗掉批准。
func TestBatchRejectsAnyChangeAndDeletesNothing(t *testing.T) {
	cases := map[string]func(t *testing.T, d *DB, room, pm string, targets []string, other string){
		"其中一位新增訊息": func(t *testing.T, d *DB, room, pm string, targets []string, other string) {
			requireRoomTestOK(t, d.AddMessage(targets[1], "user", "新資料", ""))
		},
		"其中一位新增佇列": func(t *testing.T, d *DB, room, pm string, targets []string, other string) {
			_, err := d.EnqueueMessage(targets[2], "排隊", "")
			requireRoomTestOK(t, err)
		},
		"其中一位忙碌": func(t *testing.T, d *DB, room, pm string, targets []string, other string) {
			requireRoomTestOK(t, d.UpdateSessionStatus(targets[0], SessionStatusRunning))
		},
		"其中一位被派工": func(t *testing.T, d *DB, room, pm string, targets []string, other string) {
			_, err := d.DispatchRoomJob(room, pm, targets[1], "work")
			requireRoomTestOK(t, err)
		},
		"其中一位移出工作室": func(t *testing.T, d *DB, room, pm string, targets []string, other string) {
			members := []RoomMember{{SessionID: pm, Role: RoomRolePM}, {SessionID: targets[0], Role: RoomRoleWorker}, {SessionID: targets[2], Role: RoomRoleWorker}, {SessionID: other, Role: RoomRoleWorker}}
			requireRoomTestOK(t, d.UpdateRoom(room, nil, &members, pm))
		},
		"PM 交接": func(t *testing.T, d *DB, room, pm string, targets []string, other string) {
			members := []RoomMember{{SessionID: other, Role: RoomRolePM}, {SessionID: pm, Role: RoomRoleWorker}}
			for _, id := range targets {
				members = append(members, RoomMember{SessionID: id, Role: RoomRoleWorker})
			}
			requireRoomTestOK(t, d.UpdateRoom(room, nil, &members, pm))
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			d, room, pm, targets, other := batchRoom(t)
			id := approvedBatch(t, d, room, pm, targets)
			change(t, d, room, pm, targets, other)
			if err := d.DeleteSessionsApproved(targets, room, pm, id); err == nil {
				t.Fatal("有變動／不合格仍刪除")
			}
			if countSessions(t, d, targets...) < 2 {
				t.Fatal("拒絕仍刪了部分成員")
			}
		})
	}
}

func TestBatchBindingAndRequestScope(t *testing.T) {
	d, room, pm, targets, other := batchRoom(t)
	id := approvedBatch(t, d, room, pm, targets[:2])
	if err := d.DeleteSessionsApproved(targets, room, pm, id); err == nil {
		t.Fatal("批准兩位卻刪三位")
	}
	if err := d.DeleteSessionsApproved(targets[:1], room, pm, id); err == nil {
		t.Fatal("批准兩位卻只刪其中一位仍通過")
	}
	if err := d.DeleteSessionsApproved(targets[:2], room, other, id); err == nil {
		t.Fatal("可換 PM")
	}
	single, _, err := d.RequestOperationApproval("delete_session", room, pm, targets[1])
	requireRoomTestOK(t, err)
	requireRoomTestOK(t, d.ApproveOperation(single))
	if err := d.DeleteSessionsApproved([]string{targets[1]}, room, pm, single); err == nil {
		t.Fatal("單筆批准可冒充批次")
	}
	if err := d.DeleteSessionApproved(targets[1], room, pm, id); err == nil {
		t.Fatal("批次批准可冒充單筆")
	}
	key, _ := SessionBatchKey([]string{pm, other})
	if _, _, err := d.RequestOperationApproval("delete_sessions", room, pm, key); err == nil {
		t.Fatal("名單含 PM 仍可申請批准")
	}
	key, _ = SessionBatchKey([]string{"not-a-session"})
	if _, _, err := d.RequestOperationApproval("delete_sessions", room, pm, key); err == nil {
		t.Fatal("名單含非本室成員仍可申請批准")
	}
}

func TestBatchErrorsDistinguishStaleFromUnapproved(t *testing.T) {
	d, room, pm, targets, _ := batchRoom(t)
	key, _ := SessionBatchKey(targets)
	pending, _, err := d.RequestOperationApproval("delete_sessions", room, pm, key)
	requireRoomTestOK(t, err)
	if err := d.DeleteSessionsApproved(targets, room, pm, pending); !errors.Is(err, ErrOperationApproval) {
		t.Fatalf("未批准：%v", err)
	}
	id := approvedBatch(t, d, room, pm, targets)
	requireRoomTestOK(t, d.AddMessage(targets[0], "user", "新資料", ""))
	if err := d.DeleteSessionsApproved(targets, room, pm, id); !errors.Is(err, ErrOperationStale) {
		t.Fatalf("狀態已變：%v", err)
	}
}
