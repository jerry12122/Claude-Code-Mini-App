package ws

import (
	"context"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

// 走真正的原生路徑：delete_session 建問答卡 → 使用者擁有者連線選「批准這次操作」→ 刪除。
// 請求與回答之間只有無關成員活動時，批准必須有效；目標有變動則必須拒絕。
func TestDeleteSessionApprovalOverOwnerWS(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(t *testing.T, database *db.DB, pm, target, other string)
		wantErr bool
	}{
		{"無關成員與 PM 活動", func(t *testing.T, database *db.DB, pm, target, other string) {
			for _, f := range []func() error{
				func() error { return database.AddMessage(other, "user", "別人的對話", "") },
				func() error { return database.UpdateSessionStatus(other, db.SessionStatusRunning) },
				func() error { return database.UpdateSessionStatus(other, db.SessionStatusIdle) },
				func() error { return database.AddMessage(pm, "user", "PM 一般聊天", "") },
			} {
				if err := f(); err != nil {
					t.Fatal(err)
				}
			}
		}, false},
		{"目標新增訊息", func(t *testing.T, database *db.DB, pm, target, other string) {
			if err := database.AddMessage(target, "user", "新資料", ""); err != nil {
				t.Fatal(err)
			}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database, url := startFlaggedServer(t, "owner_conn")
			mk := func(name string) string {
				s, err := database.CreateSession(name, "", "", "bypassPermissions", "claude", nil, "agent")
				if err != nil {
					t.Fatal(err)
				}
				return s.ID
			}
			pm, target, other := mk("PM"), mk("target"), mk("other")
			room, err := database.CreateRoom("room", []db.RoomMember{{SessionID: pm, Role: db.RoomRolePM}, {SessionID: target, Role: db.RoomRoleWorker}, {SessionID: other, Role: db.RoomRoleWorker}})
			if err != nil {
				t.Fatal(err)
			}
			c := dialClient(t, url(pm))
			c.await(t, "sync", isType("sync"))
			type result struct {
				id  string
				err error
			}
			done := make(chan result, 1)
			go func() {
				id, err := RequestOperationApproval(context.Background(), database, "delete_session", room.ID, pm, target)
				done <- result{id, err}
			}()
			question := c.await(t, "確認", isType("question_request"))
			rid := question["question"].(map[string]any)["request_id"].(string)
			tc.change(t, database, pm, target, other)
			c.send(t, map[string]any{"type": "question_answer", "request_id": rid, "answers": []any{map[string]any{"selected": []string{"批准這次操作"}}}})
			var r result
			select {
			case r = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("使用者批准後請求沒有結束")
			}
			if r.err != nil {
				t.Fatalf("使用者已原生批准，取得批准卻失敗：%v", r.err)
			}
			err = DeleteSessionApproved(database, target, room.ID, pm, r.id)
			if tc.wantErr {
				if err == nil {
					t.Fatal("目標已變動，批准仍可刪除")
				}
				return
			}
			if err != nil {
				t.Fatalf("無關活動使已批准的刪除失敗：%v", err)
			}
		})
	}
}
