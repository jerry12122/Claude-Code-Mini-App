package api

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/fasthttp/websocket"
	fiberws "github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

func TestPutGeneralQueueDeliveryChangeBroadcastsWithoutClearingQuotaResume(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/general_delivery_broadcast.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	h := NewSettingsHandler(database, 90)
	app.Put("/settings/general", h.PutGeneral)
	app.Get("/sessions/:id/ws", fiberws.New(ws.NewHandler(database, "", ws.ShellOpts{}, nil, tg.NotifyConfig{})))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })

	if code, raw := doGeneral(t, app, "PUT", `{"autoResumeOnQuota":true,"quotaGuardEnabled":true,"quotaGuardPercent":90,"queueDelivery":"each"}`); code != 200 {
		t.Fatalf("初始化設定失敗 %d %s", code, raw)
	}
	s := newSession(t, database, "live-delivery")
	if _, err := database.EnqueueMessage(s.ID, "A", ""); err != nil {
		t.Fatal(err)
	}
	if err := database.SetQueuePaused(s.ID, true); err != nil {
		t.Fatal(err)
	}
	if ok, err := database.TransitionQuotaResume(s.ID, db.QuotaResumeNone, db.QuotaResumeWaiting, "2026-11-18T10:01:00Z", false); err != nil || !ok {
		t.Fatalf("arm waiting ok=%v err=%v", ok, err)
	}
	_, _, genBefore, err := database.SnapshotQuotaResume(s.ID)
	if err != nil {
		t.Fatal(err)
	}

	url := "ws://" + ln.Addr().String() + "/sessions/" + s.ID + "/ws"
	watch := func() (ready <-chan struct{}, updates <-chan map[string]any) {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		readyCh := make(chan struct{})
		upCh := make(chan map[string]any, 4)
		go func() {
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			synced := false
			for {
				_, payload, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var msg map[string]any
				if json.Unmarshal(payload, &msg) != nil {
					continue
				}
				if !synced && msg["type"] == "sync" {
					synced = true
					close(readyCh)
					continue
				}
				if msg["type"] == "queue_update" {
					upCh <- msg
				}
			}
		}()
		return readyCh, upCh
	}

	r1, u1 := watch()
	r2, u2 := watch()
	for _, r := range []<-chan struct{}{r1, r2} {
		select {
		case <-r:
		case <-time.After(5 * time.Second):
			t.Fatal("未收到初始 sync")
		}
	}

	if code, raw := doGeneral(t, app, "PUT", `{"autoResumeOnQuota":true,"quotaGuardEnabled":true,"quotaGuardPercent":90,"queueDelivery":"batch"}`); code != 200 {
		t.Fatalf("切到 batch 失敗 %d %s", code, raw)
	}
	for _, ch := range []<-chan map[string]any{u1, u2} {
		select {
		case msg := <-ch:
			if msg["queue_delivery"] != db.QueueDeliveryBatch {
				t.Fatalf("queue_update 應帶 queue_delivery=batch，got %v", msg)
			}
			if msg["quota_resume_state"] != db.QuotaResumeWaiting || msg["quota_resume_at"] != "2026-11-18T10:01:00Z" || msg["queue_paused"] != true {
				t.Fatalf("queueDelivery 變更不得清除 quota_resume 或 queue_paused: %v", msg)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("已連線 WS 未收到 queueDelivery 變更推播")
		}
	}

	stateAfter, atAfter, _, err := database.GetQuotaResume(s.ID)
	if err != nil || stateAfter != db.QuotaResumeWaiting || atAfter != "2026-11-18T10:01:00Z" {
		t.Fatalf("只改 queueDelivery 不得更動 quota_resume state=%s at=%s err=%v", stateAfter, atAfter, err)
	}
	if _, _, genAfter, err := database.SnapshotQuotaResume(s.ID); err != nil || genAfter != genBefore {
		t.Fatalf("只改 queueDelivery 不得更動 quota_resume gen=%d (before=%d) err=%v", genAfter, genBefore, err)
	}
	sessAfter, err := database.GetSession(s.ID)
	if err != nil || sessAfter.Status != db.SessionStatusIdle {
		t.Fatalf("只改 queueDelivery 不得啟動 runner: %+v %v", sessAfter, err)
	}
}
