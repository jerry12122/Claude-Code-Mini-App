package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/fasthttp/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/api"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	mymcp "github.com/jerry12122/Claude-Code-Mini-App/internal/mcp"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/quota"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

const roomWakeHeader = "X-Miniapp-Room-Wake"

type roomRuntime struct {
	db           *db.DB
	address      string
	wakeToken    string
	toolKey      string
	quotaRefresh func(context.Context, string) (quota.Snapshot, error)
}

func newRoomRuntime(database *db.DB, port int) roomRuntime {
	return roomRuntime{db: database, address: fmt.Sprintf("127.0.0.1:%d", port), wakeToken: rand.Text(), toolKey: rand.Text()}
}

func (r roomRuntime) registerRoutes(app *fiber.App, auth fiber.Handler, quotaSvc *quota.Service) {
	h := api.NewRoomsHandler(r.db, quotaSvc)
	h.EditQueued = func(ctx context.Context, roomID, expectedPM string, id int64, previous, content string) error {
		return ws.EditRoomQueuedMessage(ctx, r.db, roomID, expectedPM, id, previous, content)
	}
	h.BatchQueued = func(ctx context.Context, roomID, expectedPM, requestID string, items []db.QueueBatchItem, cancelID string) (string, error) {
		return ws.ChangeQueueBatch(ctx, r.db, roomID, expectedPM, requestID, items, cancelID)
	}
	h.UpdateMembers = func(ctx context.Context, roomID string, name *string, members *[]db.RoomMember, expected ...string) error {
		return ws.UpdateRoomMembers(ctx, r.db, roomID, name, members, expected...)
	}
	h.NotifyQueue = func(sessionID string) {
		ws.BroadcastQueue(r.db, sessionID)
	}
	h.OnSharesRevoked = func(ids []int64) {
		for _, id := range ids {
			ws.KickShare(id)
		}
	}
	app.Get("/rooms", auth, h.List)
	app.Post("/rooms", auth, h.Create)
	app.Get("/rooms/:id", auth, h.Get)
	app.Put("/rooms/:id", auth, h.Update)
	app.Delete("/rooms/:id", auth, h.Delete)
	app.Get("/rooms/:id/timeline", auth, h.Timeline)
	app.Get("/rooms/:id/queue", auth, h.ReadQueue)
	app.Get("/rooms/:id/board", auth, h.Board)
	app.Put("/rooms/:id/board", auth, h.SaveMemo)
	app.Post("/rooms/:id/messages", auth, h.SendToPM)
	app.Patch("/rooms/:id/messages/:queue_id", auth, h.EditQueuedMessage)
	app.Post("/rooms/:id/messages/batch", auth, h.QueueBatch)
	app.Delete("/rooms/:id/messages/batch/:batch_id", auth, h.QueueBatch)
	app.Get("/rooms/:id/approval", auth, r.approvalPending)
	app.Post("/rooms/:id/approval", auth, r.approvalAnswer)
	app.Post("/mcp/room", r.mcpAuth, adaptor.HTTPHandler(mymcp.NewRoomHTTPHandler(r.db, quotaSvc, r.resetMemberSession)))
	r.registerTaskRoutes(app, auth)
}

// 批准卡只給使用者看、只給使用者答；agent 憑證（MCP／worker）一律 403，訪客靠路由白名單預設拒絕。
func approvalAgentDenied(c *fiber.Ctx) bool {
	agent, _ := c.Locals("mcp_agent").(bool)
	if agent {
		_ = c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "agent 不可查看或回答批准；請由使用者在工作室回答"})
	}
	return agent
}

// GET /rooms/:id/approval：這間工作室目前等使用者回答的批准卡，沒有就 {"approval": null}。
func (r roomRuntime) approvalPending(c *fiber.Ctx) error {
	if approvalAgentDenied(c) {
		return nil
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"approval": ws.PendingOperationApproval(c.Params("id"))})
}

// POST /rooms/:id/approval {"id","decision":"approve"|"cancel"}：id 對不上、已回答或已逾時回 409。
func (r roomRuntime) approvalAnswer(c *fiber.Ctx) error {
	if approvalAgentDenied(c) {
		return nil
	}
	var in struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
	}
	if err := c.BodyParser(&in); err != nil || in.ID == "" || (in.Decision != "approve" && in.Decision != "cancel") {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "需要 id 與 decision（approve 或 cancel）"})
	}
	if err := ws.AnswerOperationApproval(c.Params("id"), in.ID, in.Decision == "approve"); err != nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": err.Error()})
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (r roomRuntime) listen(ctx context.Context, app *fiber.App, ln net.Listener) error {
	watchCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.watch(watchCtx)
	}()
	taskDone := make(chan struct{})
	go func() {
		defer close(taskDone)
		r.watchTasks(watchCtx)
	}()
	go ws.SecretVault().Run(watchCtx) // 到期的密文要清零，不能只靠下次存取時才發現過期
	quotaDone := make(chan struct{})
	go func() {
		defer close(quotaDone)
		r.watchQuota(watchCtx)
	}()
	scheduleDone := make(chan struct{})
	go func() {
		defer close(scheduleDone)
		r.watchSchedules(watchCtx)
	}()
	defer func() {
		stop()
		<-done
		<-quotaDone
		<-taskDone
		<-scheduleDone
	}()
	return app.Listener(ln)
}

func (r roomRuntime) pmToken(roomID, sessionID string) string {
	mac := hmac.New(sha256.New, []byte(r.toolKey))
	mac.Write([]byte(roomID + ":" + sessionID))
	return hex.EncodeToString(mac.Sum(nil))
}

func (r roomRuntime) bridge(sessionID string) (string, string) {
	roomID, err := r.db.RoomForPM(sessionID)
	if err != nil {
		return "", ""
	}
	return "http://" + r.address + "/mcp/room", r.pmToken(roomID, sessionID)
}

func (r roomRuntime) mcpAuth(c *fiber.Ctx) error {
	sessionID := c.Get(mymcp.PermSessionHeader)
	if sessionID == "" || !c.Context().RemoteIP().IsLoopback() || c.Get("Authorization") == "" {
		return fiber.ErrUnauthorized
	}
	roomID, err := r.db.RoomForPM(sessionID)
	if err != nil || subtle.ConstantTimeCompare([]byte(c.Get("Authorization")), []byte("Bearer "+r.pmToken(roomID, sessionID))) != 1 {
		return fiber.ErrForbidden
	}
	if err := readJSONBody(c, 256<<10); err != nil {
		return err
	}
	return c.Next()
}

func (r roomRuntime) wsAuth(normal fiber.Handler) fiber.Handler {
	return func(c *fiber.Ctx) error {
		token := c.Get(roomWakeHeader)
		if token == "" {
			return normal(c)
		}
		if !c.Context().RemoteIP().IsLoopback() || subtle.ConstantTimeCompare([]byte(token), []byte(r.wakeToken)) != 1 {
			return fiber.ErrUnauthorized
		}
		c.Locals("room_wake", true)
		return c.Next()
	}
}

// The clock observes state without starting an idle PM. Only a queued user message or report can wake it.
func (r roomRuntime) watch(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reportedPMs, err := r.db.DeliverRoomReportsAndListPMs()
			if err != nil {
				slog.Error("[room] monitor", "err", err)
				continue
			}
			for _, pmID := range reportedPMs {
				ws.BroadcastQueue(r.db, pmID)
			}
			ids, err := r.db.RoomSessionsToWake()
			if err != nil {
				slog.Error("[room] pending input", "err", err)
				continue
			}
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				if err := r.wake(ctx, id); err != nil {
					slog.Warn("[room] wake will retry", "session", id, "err", err)
				}
			}
		}
	}
}

// wakeSession 以內部喚醒身分連上該 session 的 WS，送出 msg，讀到 doneType 事件後回傳該事件原文。
func (r roomRuntime) wakeSession(ctx context.Context, sessionID string, timeout time.Duration, msg any, doneType string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws://"+r.address+"/sessions/"+sessionID+"/ws", http.Header{roomWakeHeader: {r.wakeToken}})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetWriteDeadline(deadline)
	_ = conn.SetReadDeadline(deadline)
	if err := conn.WriteJSON(msg); err != nil {
		return nil, err
	}
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return nil, err
		}
		var event struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(payload, &event) == nil && event.Type == doneType {
			return payload, nil
		}
	}
}

func (r roomRuntime) wake(ctx context.Context, sessionID string) error {
	payload, err := r.wakeSession(ctx, sessionID, 2*time.Second, map[string]string{"type": "room_drain"}, "room_drained")
	if err != nil {
		return err
	}
	var ack struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(payload, &ack) == nil && ack.Code == "unsupported" {
		return db.ErrCodexQuestionsSource
	}
	return nil
}

// resetMemberSession 連上該 session 的 WS，等重置真正做完才回 nil。送出不算成功。
// 這裡的狀態檢查擋不住檢查之後才開始的任務；喚醒連線會在 dispatch 鎖內再查一次。
func (r roomRuntime) resetMemberSession(ctx context.Context, sessionID, roomID, pmID string) error {
	sess, err := r.db.GetSession(sessionID)
	if err != nil {
		return err
	}
	if sess.Status != db.SessionStatusIdle {
		return fmt.Errorf("session 忙碌（%s），未重置", sess.Status)
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws://"+r.address+"/sessions/"+sessionID+"/ws", http.Header{roomWakeHeader: {r.wakeToken}})
	if err != nil {
		return fmt.Errorf("沒有連上 session：%w", err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetWriteDeadline(deadline)
	_ = conn.SetReadDeadline(deadline)
	if err := conn.WriteJSON(map[string]any{
		"type": "reset_context", "require_idle": true, "room_id": roomID, "pm_session_id": pmID, "operation_approval": db.OperationApprovalFromContext(ctx),
	}); err != nil {
		return err
	}
	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("重置沒有完成：%w", err)
		}
		var event struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			Content string `json:"content"`
		}
		if json.Unmarshal(payload, &event) != nil {
			continue
		}
		if event.Type == "reset" {
			return nil
		}
		if event.Type == "error" || event.Type == "input_rejected" || event.Code == "update_in_progress" {
			if event.Content == "" {
				event.Content = "重置被拒絕"
			}
			return fmt.Errorf("%s", event.Content)
		}
	}
}
