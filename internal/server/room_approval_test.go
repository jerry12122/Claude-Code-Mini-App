package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func approvalHTTP(t *testing.T, base, method, path, body, token string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var data map[string]any
	_ = json.NewDecoder(res.Body).Decode(&data)
	return res.StatusCode, data
}

// 工作室畫面用的 REST：GET 看待批准卡、POST 回答；回答要對得上 id，且只收一次。
func TestStudioApprovalRESTFlow(t *testing.T) {
	d, r, _ := startCloseout(t, false)
	pm, roomID, worker, _ := closeoutMembers(t, d)
	base := "http://" + r.address
	path := "/rooms/" + roomID + "/approval"
	if status, body := approvalHTTP(t, base, "GET", path, "", ""); status != 200 || body["approval"] != nil {
		t.Fatalf("沒有待批准時應回 200 且 approval 為 null：%d %v", status, body)
	}
	for _, choice := range []string{"cancel", "approve"} {
		done := make(chan error, 1)
		var approvedID string
		go func() {
			id, err := ws.RequestOperationApproval(context.Background(), d, "delete_session", roomID, pm.ID, worker.ID)
			approvedID = id
			done <- err
		}()
		var card map[string]any
		deadline := time.Now().Add(5 * time.Second)
		for card == nil && time.Now().Before(deadline) {
			_, body := approvalHTTP(t, base, "GET", path, "", "")
			card, _ = body["approval"].(map[string]any)
			time.Sleep(10 * time.Millisecond)
		}
		if card == nil {
			t.Fatal("工作室看不到待批准卡")
		}
		targets, _ := card["targets"].([]any)
		if card["action"] != "delete_session" || card["room_id"] != roomID || len(targets) != 1 || card["expires_at"] == "" || card["consequence"] == "" {
			t.Fatalf("批准卡內容不完整：%v", card)
		}
		id := card["id"].(string)
		if status, _ := approvalHTTP(t, base, "POST", path, `{"id":"forged","decision":"approve"}`, ""); status != 409 {
			t.Fatalf("偽造 id 應 409：%d", status)
		}
		if status, _ := approvalHTTP(t, base, "POST", path, fmt.Sprintf(`{"id":%q,"decision":"maybe"}`, id), ""); status != 400 {
			t.Fatalf("不明決定應 400：%d", status)
		}
		if status, _ := approvalHTTP(t, base, "POST", path, fmt.Sprintf(`{"id":%q}`, id), ""); status != 400 {
			t.Fatalf("缺決定應 400：%d", status)
		}
		if _, err := d.GetSession(worker.ID); err != nil {
			t.Fatal("回答前已刪除")
		}
		if status, _ := approvalHTTP(t, base, "POST", path, fmt.Sprintf(`{"id":%q,"decision":%q}`, id, choice), ""); status != 204 {
			t.Fatalf("回答應 204：%d", status)
		}
		if status, _ := approvalHTTP(t, base, "POST", path, fmt.Sprintf(`{"id":%q,"decision":"approve"}`, id), ""); status != 409 {
			t.Fatalf("同一張卡重複回答應 409：%d", status)
		}
		select {
		case err := <-done:
			if choice == "cancel" && !errors.Is(err, db.ErrOperationApproval) {
				t.Fatalf("取消應回未批准：%v", err)
			}
			if choice == "approve" && (err != nil || approvedID == "") {
				t.Fatalf("批准應成功：%v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("回答後請求沒有結束")
		}
		if _, body := approvalHTTP(t, base, "GET", path, "", ""); body["approval"] != nil {
			t.Fatal("回答後待批准卡仍在")
		}
	}
}

// agent 憑證不能看也不能答；沒帶憑證的使用者路徑照常。
func TestStudioApprovalRESTRejectsAgentToken(t *testing.T) {
	base := startTestServer(t, "no_auth: true\nmcp_token: workflow-test-agent\n")
	status, session := approvalHTTP(t, base, "POST", "/sessions", `{"name":"PM","agent_type":"claude","input_mode":"agent"}`, "")
	if status != 201 {
		t.Fatalf("create=%d %v", status, session)
	}
	status, room := approvalHTTP(t, base, "POST", "/rooms", fmt.Sprintf(`{"name":"room","members":[{"session_id":%q,"role":"pm"}]}`, session["id"]), "")
	if status != 201 {
		t.Fatalf("room=%d %v", status, room)
	}
	path := "/rooms/" + room["id"].(string) + "/approval"
	if status, _ := approvalHTTP(t, base, "GET", path, "", "workflow-test-agent"); status != 403 {
		t.Fatalf("agent 讀批准卡：%d", status)
	}
	if status, _ := approvalHTTP(t, base, "POST", path, `{"id":"x","decision":"approve"}`, "workflow-test-agent"); status != 403 {
		t.Fatalf("agent 回答批准卡：%d", status)
	}
	if status, _ := approvalHTTP(t, base, "GET", path, "", ""); status != 200 {
		t.Fatalf("使用者讀批准卡：%d", status)
	}
	if status, _ := approvalHTTP(t, base, "POST", path, `{"id":"x","decision":"approve"}`, ""); status != 409 {
		t.Fatalf("使用者對不存在的卡回答應 409：%d", status)
	}
}
