package ws

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

type approvalRig struct {
	database *db.DB
	room, pm string
	targets  []string
	other    string
}

func newApprovalRig(t *testing.T) *approvalRig {
	t.Helper()
	database, err := db.Open(t.TempDir() + "/approval.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	mk := func(name string) string {
		s, err := database.CreateSession(name, "", "", "bypassPermissions", "claude", nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	r := &approvalRig{database: database, pm: mk("PM"), other: mk("other")}
	members := []db.RoomMember{{SessionID: r.pm, Role: db.RoomRolePM}, {SessionID: r.other, Role: db.RoomRoleWorker}}
	for _, n := range []string{"t1", "t2", "t3"} {
		id := mk(n)
		r.targets = append(r.targets, id)
		members = append(members, db.RoomMember{SessionID: id, Role: db.RoomRoleWorker})
	}
	room, err := database.CreateRoom("room", members)
	if err != nil {
		t.Fatal(err)
	}
	r.room = room.ID
	return r
}

type approvalCall struct {
	id  string
	err error
}

// 發出批准請求，並等它出現在工作室的待批准清單。
func (r *approvalRig) request(t *testing.T, ctx context.Context, action, target string) (chan approvalCall, *OperationApproval) {
	t.Helper()
	done := make(chan approvalCall, 1)
	go func() {
		id, err := RequestOperationApproval(ctx, r.database, action, r.room, r.pm, target)
		done <- approvalCall{id, err}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if a := PendingOperationApproval(r.room); a != nil {
			return done, a
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("待批准請求沒有出現在工作室")
	return nil, nil
}

func batchKey(t *testing.T, ids ...string) string {
	t.Helper()
	k, err := db.SessionBatchKey(ids)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func waitCall(t *testing.T, done chan approvalCall) approvalCall {
	t.Helper()
	select {
	case c := <-done:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("請求沒有結束")
		return approvalCall{}
	}
}

func existing(d *db.DB, ids ...string) int {
	n := 0
	for _, id := range ids {
		if _, err := d.GetSession(id); err == nil {
			n++
		}
	}
	return n
}

func TestStudioApprovalBatchDeleteWithOneApproval(t *testing.T) {
	r := newApprovalRig(t)
	done, a := r.request(t, context.Background(), "delete_sessions", batchKey(t, r.targets...))
	if a.Action != "delete_sessions" || a.RoomID != r.room || len(a.Targets) != 3 || a.ExpiresAt == "" || a.Consequence == "" {
		t.Fatalf("待批准內容不完整：%+v", a)
	}
	names := map[string]bool{}
	for _, tg := range a.Targets {
		names[tg.Name] = true
	}
	if !names["t1"] || !names["t2"] || !names["t3"] {
		t.Fatalf("批准卡要列出每位目標的名稱：%+v", a.Targets)
	}
	if existing(r.database, r.targets...) != 3 {
		t.Fatal("批准前已刪除")
	}
	// 使用者回答之前，工作室其他活動不影響批准。
	if err := r.database.AddMessage(r.other, "user", "別人的對話", ""); err != nil {
		t.Fatal(err)
	}
	if err := AnswerOperationApproval(r.room, a.ID, true); err != nil {
		t.Fatal(err)
	}
	c := waitCall(t, done)
	if c.err != nil {
		t.Fatalf("批准後請求失敗：%v", c.err)
	}
	if err := DeleteSessionsApproved(r.database, r.targets, r.room, r.pm, c.id); err != nil {
		t.Fatal(err)
	}
	if existing(r.database, r.targets...) != 0 || existing(r.database, r.pm, r.other) != 2 {
		t.Fatal("整批刪除結果不對")
	}
	if PendingOperationApproval(r.room) != nil {
		t.Fatal("回答後待批准請求仍在")
	}
}

func TestStudioApprovalCancelAndTimeoutNeverApprove(t *testing.T) {
	r := newApprovalRig(t)
	done, a := r.request(t, context.Background(), "delete_sessions", batchKey(t, r.targets...))
	if err := AnswerOperationApproval(r.room, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if c := waitCall(t, done); !errors.Is(c.err, db.ErrOperationApproval) {
		t.Fatalf("取消應回未批准：%v", c.err)
	}
	if PendingOperationApproval(r.room) != nil {
		t.Fatal("取消後待批准請求仍在")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done, a = r.request(t, ctx, "delete_sessions", batchKey(t, r.targets...))
	cancel()
	if c := waitCall(t, done); c.err == nil || c.id != "" {
		t.Fatalf("逾時／取消呼叫不得當成批准：%+v", c)
	}
	if err := AnswerOperationApproval(r.room, a.ID, true); err == nil {
		t.Fatal("請求結束後仍可批准")
	}
	if existing(r.database, r.targets...) != 3 {
		t.Fatal("取消／逾時仍刪了資料")
	}
}

func TestStudioApprovalAnswerBindingAndSingleUse(t *testing.T) {
	r := newApprovalRig(t)
	done, a := r.request(t, context.Background(), "delete_sessions", batchKey(t, r.targets...))
	if err := AnswerOperationApproval(r.room, "forged", true); err == nil {
		t.Fatal("偽造 id 可批准")
	}
	if err := AnswerOperationApproval("other-room", a.ID, true); err == nil {
		t.Fatal("跨工作室可批准")
	}
	if _, err := RequestOperationApproval(context.Background(), r.database, "delete_sessions", r.room, r.pm, batchKey(t, r.targets[:1]...)); err == nil {
		t.Fatal("同一工作室同時兩個待批准")
	}
	if err := AnswerOperationApproval(r.room, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := AnswerOperationApproval(r.room, a.ID, true); err == nil {
		t.Fatal("同一批准可重複回答")
	}
	c := waitCall(t, done)
	if c.err != nil {
		t.Fatal(c.err)
	}
	if err := DeleteSessionsApproved(r.database, r.targets[:2], r.room, r.pm, c.id); err == nil {
		t.Fatal("批准三位卻刪兩位")
	}
	if err := DeleteSessionApproved(r.database, r.targets[0], r.room, r.pm, c.id); err == nil {
		t.Fatal("批次批准冒充單筆")
	}
	if existing(r.database, r.targets...) != 3 {
		t.Fatal("拒絕仍刪了資料")
	}
}

func TestStudioApprovalSingleDeleteUnrelatedVsTargetChange(t *testing.T) {
	for _, unrelated := range []bool{true, false} {
		r := newApprovalRig(t)
		done, a := r.request(t, context.Background(), "delete_session", r.targets[0])
		who := r.targets[0]
		if unrelated {
			who = r.other
		}
		if err := r.database.AddMessage(who, "user", "活動", ""); err != nil {
			t.Fatal(err)
		}
		if err := AnswerOperationApproval(r.room, a.ID, true); err != nil {
			t.Fatal(err)
		}
		c := waitCall(t, done)
		if c.err != nil {
			t.Fatal(c.err)
		}
		err := DeleteSessionApproved(r.database, r.targets[0], r.room, r.pm, c.id)
		if unrelated && err != nil {
			t.Fatalf("無關活動使批准失效：%v", err)
		}
		if !unrelated && !errors.Is(err, db.ErrOperationStale) {
			t.Fatalf("目標變動應為已失效：%v", err)
		}
	}
}

func TestBatchDeleteRefusesBusyMemberAndDeletesNothing(t *testing.T) {
	r := newApprovalRig(t)
	done, a := r.request(t, context.Background(), "delete_sessions", batchKey(t, r.targets...))
	if err := AnswerOperationApproval(r.room, a.ID, true); err != nil {
		t.Fatal(err)
	}
	c := waitCall(t, done)
	if c.err != nil {
		t.Fatal(c.err)
	}
	taskStart(r.targets[1], func() {}, -1)
	defer taskEnd(r.targets[1], -1)
	if err := DeleteSessionsApproved(r.database, r.targets, r.room, r.pm, c.id); err == nil {
		t.Fatal("有成員忙碌仍整批刪除")
	}
	if existing(r.database, r.targets...) != 3 {
		t.Fatal("忙碌拒絕仍刪了部分成員")
	}
}

func TestWorkflowApprovedRoomDeleteRefusesLingeringTask(t *testing.T) {
	r := newResetRig(t)
	id, _, err := r.database.RequestOperationApproval("room_delete", r.room, r.pm, r.room)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.database.ApproveOperation(id); err != nil {
		t.Fatal(err)
	}
	cancelled := false
	taskStart(r.worker, func() { cancelled = true }, -1)
	defer taskEnd(r.worker, -1)
	if err := DeleteRoomApproved(r.database, r.room, r.pm, id); err == nil || cancelled {
		t.Fatalf("仍在執行的成員被刪／中斷：%v %v", err, cancelled)
	}
	if _, err := r.database.GetRoom(r.room); err != nil {
		t.Fatal("工作室被刪除", err)
	}
}
