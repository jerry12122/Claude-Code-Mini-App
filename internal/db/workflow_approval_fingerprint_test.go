package db

import (
	"errors"
	"testing"
)

// 三人工作室：PM、被刪目標、無關成員。
func approvalRoom(t *testing.T) (d *DB, room, pm, target, other string) {
	t.Helper()
	d = roomTestDB(t)
	p := roomSession(t, d, "PM", "claude")
	tg := roomSession(t, d, "target", "claude")
	o := roomSession(t, d, "other", "claude")
	r, err := d.CreateRoom("room", []RoomMember{{SessionID: p.ID, Role: RoomRolePM}, {SessionID: tg.ID, Role: RoomRoleWorker}, {SessionID: o.ID, Role: RoomRoleWorker}})
	requireRoomTestOK(t, err)
	return d, r.ID, p.ID, tg.ID, o.ID
}

func approvedDelete(t *testing.T, d *DB, room, pm, target string) string {
	t.Helper()
	id, _, err := d.RequestOperationApproval("delete_session", room, pm, target)
	requireRoomTestOK(t, err)
	requireRoomTestOK(t, d.ApproveOperation(id))
	return id
}

func targetStillExists(t *testing.T, d *DB, target string) bool {
	t.Helper()
	var n int
	requireRoomTestOK(t, d.QueryRow("SELECT COUNT(*) FROM sessions WHERE id=?", target).Scan(&n))
	return n == 1
}

// 假說：批准後，只有與目標無關的成員／PM／備忘活動，也讓合法批准失效。每種活動單獨測，找出是哪個寫入造成。
func TestDeleteApprovalSurvivesUnrelatedActivity(t *testing.T) {
	cases := map[string]func(t *testing.T, d *DB, room, pm, other string){
		"無關成員新增訊息": func(t *testing.T, d *DB, room, pm, other string) {
			requireRoomTestOK(t, d.AddMessage(other, "user", "別人的對話", ""))
		},
		"無關成員狀態往返": func(t *testing.T, d *DB, room, pm, other string) {
			requireRoomTestOK(t, d.UpdateSessionStatus(other, SessionStatusRunning))
			requireRoomTestOK(t, d.UpdateSessionStatus(other, SessionStatusIdle))
		},
		"無關成員新增佇列": func(t *testing.T, d *DB, room, pm, other string) {
			_, err := d.EnqueueMessage(other, "別人排隊", "")
			requireRoomTestOK(t, err)
		},
		"PM 一般聊天": func(t *testing.T, d *DB, room, pm, other string) {
			requireRoomTestOK(t, d.AddMessage(pm, "user", "PM 一般聊天", ""))
		},
		"PM 狀態往返": func(t *testing.T, d *DB, room, pm, other string) {
			requireRoomTestOK(t, d.UpdateSessionStatus(pm, SessionStatusRunning))
			requireRoomTestOK(t, d.UpdateSessionStatus(pm, SessionStatusIdle))
		},
		"工作室備忘更新": func(t *testing.T, d *DB, room, pm, other string) {
			requireRoomTestOK(t, d.SaveRoomMemo(room, pm, "備忘更新"))
		},
	}
	for name, activity := range cases {
		t.Run(name, func(t *testing.T) {
			d, room, pm, target, other := approvalRoom(t)
			id := approvedDelete(t, d, room, pm, target)
			activity(t, d, room, pm, other)
			if err := d.DeleteSessionApproved(target, room, pm, id); err != nil {
				t.Fatalf("無關活動使合法批准失效：%v", err)
			}
			if targetStillExists(t, d, target) {
				t.Fatal("批准成功卻沒刪除")
			}
		})
	}
}

// 負向對照：與目標／PM 身分有關的變動，批准後仍必須拒絕且不改資料。
func TestDeleteApprovalStillRejectsRelatedChanges(t *testing.T) {
	cases := map[string]func(t *testing.T, d *DB, room, pm, target, other string){
		"目標新增訊息": func(t *testing.T, d *DB, room, pm, target, other string) {
			requireRoomTestOK(t, d.AddMessage(target, "user", "新資料", ""))
		},
		"目標新增佇列": func(t *testing.T, d *DB, room, pm, target, other string) {
			_, err := d.EnqueueMessage(target, "排隊", "")
			requireRoomTestOK(t, err)
		},
		"目標狀態往返": func(t *testing.T, d *DB, room, pm, target, other string) {
			requireRoomTestOK(t, d.UpdateSessionStatus(target, SessionStatusRunning))
			requireRoomTestOK(t, d.UpdateSessionStatus(target, SessionStatusIdle))
		},
		"目標被派工": func(t *testing.T, d *DB, room, pm, target, other string) {
			_, err := d.DispatchRoomJob(room, pm, target, "work")
			requireRoomTestOK(t, err)
		},
		"目標移出工作室": func(t *testing.T, d *DB, room, pm, target, other string) {
			members := []RoomMember{{SessionID: pm, Role: RoomRolePM}, {SessionID: other, Role: RoomRoleWorker}}
			requireRoomTestOK(t, d.UpdateRoom(room, nil, &members, pm))
		},
		"目標角色改為 PM（交接）": func(t *testing.T, d *DB, room, pm, target, other string) {
			members := []RoomMember{{SessionID: target, Role: RoomRolePM}, {SessionID: pm, Role: RoomRoleWorker}, {SessionID: other, Role: RoomRoleWorker}}
			requireRoomTestOK(t, d.UpdateRoom(room, nil, &members, pm))
		},
		"PM 交接給無關成員": func(t *testing.T, d *DB, room, pm, target, other string) {
			members := []RoomMember{{SessionID: other, Role: RoomRolePM}, {SessionID: pm, Role: RoomRoleWorker}, {SessionID: target, Role: RoomRoleWorker}}
			requireRoomTestOK(t, d.UpdateRoom(room, nil, &members, pm))
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			d, room, pm, target, other := approvalRoom(t)
			id := approvedDelete(t, d, room, pm, target)
			change(t, d, room, pm, target, other)
			if err := d.DeleteSessionApproved(target, room, pm, id); err == nil {
				t.Fatal("目標／PM 相關變動後批准仍可用")
			}
			if !targetStillExists(t, d, target) {
				t.Fatal("拒絕仍刪了資料")
			}
		})
	}
}

// 負向對照：重放、跨 action／target／room、未批准、逾時都必須拒絕。
func TestDeleteApprovalReplayAndBindingStayRejected(t *testing.T) {
	d, room, pm, target, other := approvalRoom(t)
	id := approvedDelete(t, d, room, pm, target)
	if err := d.DeleteSessionApproved(other, room, pm, id); err == nil {
		t.Fatal("批准可換目標")
	}
	if err := d.DeleteSessionApproved(target, "other-room", pm, id); err == nil {
		t.Fatal("批准可換工作室")
	}
	if err := d.DeleteSessionApproved(target, room, other, id); err == nil {
		t.Fatal("批准可換 PM")
	}
	if err := d.ResetRoomMemberSession(target, room, pm, id); err == nil {
		t.Fatal("批准可換 action")
	}
	requireRoomTestOK(t, d.DeleteSessionApproved(target, room, pm, id))
	if err := d.DeleteSessionApproved(target, room, pm, id); err == nil {
		t.Fatal("批准可重放")
	}

	d, room, pm, target, _ = approvalRoom(t)
	unapproved, _, err := d.RequestOperationApproval("delete_session", room, pm, target)
	requireRoomTestOK(t, err)
	if err := d.DeleteSessionApproved(target, room, pm, unapproved); err == nil {
		t.Fatal("未批准可刪除")
	}
	expired := approvedDelete(t, d, room, pm, target)
	_, err = d.Exec("UPDATE operation_approvals SET expires_at=datetime('now','-1 second') WHERE id=?", expired)
	requireRoomTestOK(t, err)
	if err := d.DeleteSessionApproved(target, room, pm, expired); err == nil {
		t.Fatal("逾時批准可刪除")
	}
}

// 錯誤要能分辨：從未批准／偽造 ≠ 批准後狀態已變、逾時、已使用。
func TestDeleteApprovalErrorsDistinguishStaleFromUnapproved(t *testing.T) {
	d, room, pm, target, _ := approvalRoom(t)
	if err := d.DeleteSessionApproved(target, room, pm, "forged"); !errors.Is(err, ErrOperationApproval) {
		t.Fatalf("偽造應為未批准：%v", err)
	}
	pending, _, err := d.RequestOperationApproval("delete_session", room, pm, target)
	requireRoomTestOK(t, err)
	if err := d.DeleteSessionApproved(target, room, pm, pending); !errors.Is(err, ErrOperationApproval) {
		t.Fatalf("未批准應為未批准：%v", err)
	}
	changed := approvedDelete(t, d, room, pm, target)
	requireRoomTestOK(t, d.AddMessage(target, "user", "新資料", ""))
	if err := d.DeleteSessionApproved(target, room, pm, changed); !errors.Is(err, ErrOperationStale) || errors.Is(err, ErrOperationApproval) {
		t.Fatalf("狀態已變應為已失效：%v", err)
	}
	expired := approvedDelete(t, d, room, pm, target)
	_, err = d.Exec("UPDATE operation_approvals SET expires_at=datetime('now','-1 second') WHERE id=?", expired)
	requireRoomTestOK(t, err)
	if err := d.DeleteSessionApproved(target, room, pm, expired); !errors.Is(err, ErrOperationStale) {
		t.Fatalf("逾時應為已失效：%v", err)
	}
	if !targetStillExists(t, d, target) {
		t.Fatal("拒絕仍刪了資料")
	}
}
