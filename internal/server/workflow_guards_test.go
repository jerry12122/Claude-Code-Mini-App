package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// 走工作室的批准卡（使用者回答），不用 approved=true 模擬批准。
func callApprovedCloseout(t *testing.T, r roomRuntime, pmID, name string, args map[string]any) closeoutResult {
	t.Helper()
	return callAnsweredCloseout(t, r, pmID, name, args, "批准這次操作", nil)
}

func TestWorkflowMCPTokenCannotBorrowUserDeleteOrAnswer(t *testing.T) {
	base := startTestServer(t, "no_auth: true\nmcp_token: workflow-test-agent\n")
	request := func(method, path, body, token string) (int, map[string]any) {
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
	status, session := request("POST", "/sessions", `{"name":"PM","agent_type":"claude","input_mode":"agent"}`, "")
	if status != 201 {
		t.Fatalf("create=%d %v", status, session)
	}
	pm := session["id"].(string)
	status, room := request("POST", "/rooms", fmt.Sprintf(`{"name":"room","members":[{"session_id":%q,"role":"pm"}]}`, pm), "")
	if status != 201 {
		t.Fatalf("room=%d %v", status, room)
	}
	roomID := room["id"].(string)
	for _, path := range []string{"/sessions/" + pm, "/rooms/" + roomID} {
		status, _ := request("DELETE", path, "", "workflow-test-agent")
		if status != 403 {
			t.Fatalf("agent 借用 DELETE %s：%d", path, status)
		}
	}
	// 原 UI 擁有者路徑仍可完成刪除（UI 保有原本確認／復原介面）。
	for _, path := range []string{"/rooms/" + roomID, "/sessions/" + pm} {
		status, body := request("DELETE", path, "", "")
		if status != 204 {
			t.Fatalf("UI delete %s=%d %v", path, status, body)
		}
	}
}

func callAnsweredCloseout(t *testing.T, r roomRuntime, pmID, name string, args map[string]any, choice string, beforeAnswer func()) closeoutResult {
	t.Helper()
	roomID, err := r.db.RoomForPM(pmID)
	if err != nil {
		t.Fatal(err)
	}
	// 工作室畫面上的使用者：卡一出現就回答（先讓 beforeAnswer 製造「批准前狀態改變」）。
	answered := make(chan error, 1)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				answered <- nil
				return
			default:
			}
			if card := ws.PendingOperationApproval(roomID); card != nil {
				if beforeAnswer != nil {
					beforeAnswer()
				}
				answered <- ws.AnswerOperationApproval(roomID, card.ID, choice == "批准這次操作")
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	if args == nil {
		args = map[string]any{}
	}
	board, err := r.db.RoomBoard(roomID)
	if err != nil {
		t.Fatal(err)
	}
	args["expected_version"] = board.Version
	result := callCloseout(t, r, pmID, name, args)
	select {
	case err := <-answered:
		if err != nil && !result.IsError {
			t.Fatal(fmt.Errorf("使用者確認失敗：%w", err))
		}
	case <-time.After(time.Second):
		t.Fatal("確認 goroutine 未結束")
	}
	return result
}

func TestWorkflowCloseoutUserApproval(t *testing.T) {
	for _, choice := range []string{"取消", "批准這次操作"} {
		t.Run(choice, func(t *testing.T) {
			d, r, _ := startCloseout(t, true)
			pm, room, worker, _ := closeoutMembers(t, d)
			if err := d.AddMessage(worker.ID, "user", "keep", ""); err != nil {
				t.Fatal(err)
			}
			result := callAnsweredCloseout(t, r, pm.ID, "reset_session", map[string]any{"session_id": worker.ID}, choice, nil)
			messages, err := d.ListMessages(worker.ID)
			if err != nil {
				t.Fatal(err)
			}
			if choice == "取消" {
				if !result.IsError || len(messages) != 1 {
					t.Fatalf("取消改資料：%+v %v", result, messages)
				}
			} else {
				if result.IsError || !result.OK || len(messages) != 0 {
					t.Fatalf("批准未成功：%+v %v room=%s", result, messages, room)
				}
			}
		})
	}
	t.Run("批准前目標改變", func(t *testing.T) {
		d, r, _ := startCloseout(t, true)
		pm, _, worker, _ := closeoutMembers(t, d)
		changed := make(chan error, 1)
		result := callAnsweredCloseout(t, r, pm.ID, "reset_session", map[string]any{"session_id": worker.ID}, "批准這次操作", func() { changed <- d.AddMessage(worker.ID, "user", "new delivery", "") })
		if err := <-changed; err != nil {
			t.Fatal(err)
		}
		messages, err := d.ListMessages(worker.ID)
		if err != nil || !result.IsError || len(messages) != 1 {
			t.Fatalf("舊批准清掉新版資料：%+v %v %v", result, messages, err)
		}
	})
}
