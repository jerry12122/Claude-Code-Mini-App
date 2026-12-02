package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func dialOwnerQuietWS(t *testing.T, base, token, sessionID string) *websocket.Conn {
	t.Helper()
	wsBase := "ws" + strings.TrimPrefix(base, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/sessions/"+sessionID+"/ws?sync_messages=0&token="+token, nil)
	if err != nil {
		t.Fatalf("dial owner quiet ws: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read initial sync: %v", err)
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil && m["type"] == "sync" {
			return conn
		}
	}
}

func awaitWSQueueUpdate(t *testing.T, conn *websocket.Conn, wantText string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(6 * time.Second))
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("await queue_update(%q): %v", wantText, err)
		}
		var m struct {
			Type  string             `json:"type"`
			Queue []db.QueuedMessage `json:"queue"`
		}
		if json.Unmarshal(raw, &m) != nil || m.Type != "queue_update" {
			continue
		}
		for _, q := range m.Queue {
			if strings.Contains(q.Content, wantText) {
				return
			}
		}
	}
}

func TestRoomSendAndReportWatchPushQueueUpdate(t *testing.T) {
	e := newRoomEditHTTP(t)
	if err := e.d.SetQueuePaused(e.pm, true); err != nil {
		t.Fatal(err)
	}
	conn := dialOwnerQuietWS(t, e.base, e.token, e.pm)

	// 1) POST /rooms/:id/messages (SendToPM) 應在 PM 暫停時也立即推送 queue_update
	status, body := e.request("POST", "/rooms/"+e.room+"/messages", map[string]any{
		"pm_id":      e.pm,
		"request_id": "push-req-1",
		"text":       "室內即時推送甲",
	}, e.token)
	if status != http.StatusAccepted {
		t.Fatalf("SendToPM status=%d body=%s", status, body)
	}
	awaitWSQueueUpdate(t, conn, "室內即時推送甲")

	// 2) worker 派工完成 → watch() DeliverRoomReportsAndListPMs → BroadcastQueue 推送 room-report
	if _, err := e.d.DispatchRoomJob(e.room, e.pm, e.worker, "核對推送"); err != nil {
		t.Fatal(err)
	}
	wq, err := e.d.ListQueuedMessages(e.worker)
	if err != nil || len(wq) == 0 {
		t.Fatalf("ListQueuedMessages worker: %v %+v", err, wq)
	}
	input, err := e.d.PromoteQueuedMessage(e.worker, wq[len(wq)-1])
	if err != nil {
		t.Fatal(err)
	}
	reply, err := e.d.CreatePendingMessage(e.worker)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.d.BindRoomJob(e.worker, input.ID, reply); err != nil {
		t.Fatal(err)
	}
	if err := e.d.AppendMessageContent(reply, "派工完成內容乙"); err != nil {
		t.Fatal(err)
	}
	if err := e.d.FinalizeMessage(reply); err != nil {
		t.Fatal(err)
	}
	if err := e.d.FinishRoomJob(e.worker, reply, "done"); err != nil {
		t.Fatal(err)
	}
	awaitWSQueueUpdate(t, conn, "派工完成內容乙")
}
