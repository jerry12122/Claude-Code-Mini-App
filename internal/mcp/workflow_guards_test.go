package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	fiberws "github.com/gofiber/contrib/websocket"
	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/tg"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGlobalDeleteRequiresUserApproval(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/guards.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	s, err := database.CreateSession("keep", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	d := deps{db: database}
	if _, _, err := d.deleteSession(context.Background(), nil, deleteSessionIn{SessionID: s.ID}); err == nil {
		t.Fatal("缺少使用者批准仍刪除")
	}
	if _, err := database.GetSession(s.ID); err != nil {
		t.Fatal("拒絕後資料消失", err)
	}
}

func TestWorkflowMCPBoardVersions(t *testing.T) {
	database, err := db.Open(t.TempDir() + "/versions.db")
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	pm, _ := database.CreateSession("PM", "", "", "default", "claude", nil, "agent")
	worker, _ := database.CreateSession("worker", "", "", "default", "claude", nil, "agent")
	room, err := database.CreateRoom("room", []db.RoomMember{{SessionID: pm.ID, Role: db.RoomRolePM}, {SessionID: worker.ID, Role: db.RoomRoleWorker}})
	if err != nil {
		t.Fatal(err)
	}
	server := gomcp.NewServer(&gomcp.Implementation{Name: "guards", Version: "1"}, nil)
	registerRoomTools(server, database, "", func(*gomcp.CallToolRequest, string) (string, string, error) { return room.ID, pm.ID, nil }, true)
	ct, st := gomcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client, err := gomcp.NewClient(&gomcp.Implementation{Name: "c", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	call := func(name string, args map[string]any) *gomcp.CallToolResult {
		t.Helper()
		res, err := client.CallTool(t.Context(), &gomcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	version := func() string {
		t.Helper()
		res := call("get_board", map[string]any{})
		var board struct{ Version string }
		if err := json.Unmarshal([]byte(res.Content[0].(*gomcp.TextContent).Text), &board); err != nil || board.Version == "" {
			t.Fatal("board 沒有權威版本", err)
		}
		return board.Version
	}
	old := version()
	for _, expected := range []any{nil, ""} {
		args := map[string]any{"text": "lost"}
		if expected != nil {
			args["expected_version"] = expected
		}
		if !call("save_memo", args).IsError {
			t.Fatal("缺版覆寫成功")
		}
	}
	if call("save_memo", map[string]any{"text": "keep", "expected_version": old}).IsError {
		t.Fatal("新版備忘失敗")
	}
	if !call("save_memo", map[string]any{"text": "lost", "expected_version": old}).IsError {
		t.Fatal("舊版覆寫成功")
	}
	for _, expected := range []any{nil, "", old} {
		args := map[string]any{"session_id": worker.ID, "title": "測試工作", "text": "job"}
		if expected != nil {
			args["expected_version"] = expected
		}
		if !call("dispatch", args).IsError {
			t.Fatal("缺版／舊版派工成功")
		}
	}
	for _, title := range []any{nil, "", "two\nlines", strings.Repeat("甲", 121)} {
		args := map[string]any{"session_id": worker.ID, "text": "job", "expected_version": version()}
		if title != nil {
			args["title"] = title
		}
		if !call("dispatch", args).IsError {
			t.Fatal("缺少／無效標題仍派工")
		}
	}
	if call("dispatch", map[string]any{"session_id": worker.ID, "title": "測試工作", "text": "job", "expected_version": version()}).IsError {
		t.Fatal("新版派工失敗")
	}
}

func guardSocketServer(t *testing.T) (*db.DB, *deps, string) {
	t.Helper()
	database, err := db.Open(t.TempDir() + "/socket.db")
	if err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{DisableStartupMessage: true})
	app.Get("/sessions/:id/ws", func(c *fiber.Ctx) error {
		if c.Get("X-Test-Agent") == "yes" {
			c.Locals("mcp_agent", true)
		}
		return c.Next()
	}, fiberws.New(ws.NewHandler(database, "", ws.ShellOpts{}, nil, tg.NotifyConfig{})))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = app.Listener(ln) }()
	base := fmt.Sprintf("ws://%s/sessions/", ln.Addr())
	d := &deps{db: database, maxHops: DefaultMaxHops, reg: NewRegistry(func(id string) string { return base + id + "/ws" }, http.Header{"X-Test-Agent": {"yes"}})}
	t.Cleanup(func() {
		d.reg.mu.Lock()
		for _, st := range d.reg.sessions {
			_ = st.conn.Close()
		}
		d.reg.mu.Unlock()
		_ = app.Shutdown()
		_ = database.Close()
	})
	return database, d, base
}

func TestWorkflowManualCompletionAndAutomaticReportShareOneEntry(t *testing.T) {
	database, d, _ := guardSocketServer(t)
	pm, _ := database.CreateSession("PM", "", t.TempDir(), "default", "fakemcp", nil, "agent")
	a, _ := database.CreateSession("a", "", "", "default", "claude", nil, "agent")
	b, _ := database.CreateSession("b", "", "", "default", "claude", nil, "agent")
	driver, _ := database.CreateSession("外部詢問者", "", "", "default", "fakemcp", nil, "agent")
	room, err := database.CreateRoom("room", []db.RoomMember{{SessionID: pm.ID, Role: db.RoomRolePM}, {SessionID: a.ID, Role: db.RoomRoleWorker}, {SessionID: b.ID, Role: db.RoomRoleWorker}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.sendMessage(t.Context(), nil, sendMessageIn{SessionID: pm.ID, FromSessionID: driver.ID, Intent: "question", Text: "block Q:PM"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "PM running", func() bool { s, _ := database.GetSession(pm.ID); return s.Status == db.SessionStatusRunning })
	defer func() {
		e2eGate <- struct{}{}
		waitUntil(t, "PM finished", func() bool { s, _ := database.GetSession(pm.ID); return s.Status == db.SessionStatusIdle })
	}()
	jobIDs := map[string]int64{}
	for _, worker := range []string{a.ID, b.ID} {
		job, err := database.DispatchRoomJob(room.ID, pm.ID, worker, "job")
		if err != nil {
			t.Fatal(err)
		}
		jobIDs[worker] = job
		queue, _ := database.ListQueuedMessages(worker)
		input, err := database.PromoteQueuedMessage(worker, queue[0])
		if err != nil {
			t.Fatal(err)
		}
		reply, _ := database.CreatePendingMessage(worker)
		if err := database.BindRoomJob(worker, input.ID, reply); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, 12)
		for i := range 6 {
			wg.Go(func() {
				in := sendMessageIn{SessionID: pm.ID, FromSessionID: worker, Text: "completion", Intent: "completion", JobID: job}
				if i%2 == 0 {
					in.Intent = ""
					in.JobID = 0
					in.CompletionJobID = job
				}
				_, _, err := d.sendMessage(t.Context(), nil, in)
				errs <- err
			})
			wg.Go(func() {
				if err := database.FinishRoomJob(worker, reply, "done"); err != nil {
					errs <- err
					return
				}
				errs <- database.DeliverRoomReports()
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	queue, err := database.ListQueuedMessages(pm.ID)
	if err != nil || len(queue) != 2 {
		t.Fatalf("完成重複進 runnable queue：%d %v", len(queue), err)
	}
	for _, in := range []sendMessageIn{
		{FromSessionID: a.ID, Text: "completed"},
		{FromSessionID: a.ID, Intent: "question", Text: "真問題但漏 job"},
		{Intent: "question", JobID: jobIDs[a.ID], Text: "漏 source"},
		{Text: "漏所有標識"},
		{FromSessionID: a.ID, Intent: "question", JobID: jobIDs[b.ID], Text: "錯 job"},
		{FromSessionID: a.ID, Intent: "completion", JobID: jobIDs[b.ID], Text: "冒用 source"},
		{FromSessionID: "forged-source", Intent: "completion", JobID: jobIDs[a.ID], Text: "來源不存在"},
		{FromSessionID: a.ID, Intent: "question", CompletionJobID: jobIDs[a.ID], Text: "不可把問題當完工吞掉"},
	} {
		in.SessionID = pm.ID
		if _, _, err := d.sendMessage(t.Context(), nil, in); err == nil {
			t.Fatalf("缺／錯標識未拒絕：%+v", in)
		}
	}
	queue, err = database.ListQueuedMessages(pm.ID)
	if err != nil || len(queue) != 2 {
		t.Fatalf("被拒訊息進入 PM queue：%d %v", len(queue), err)
	}
	if _, _, err := d.sendMessage(t.Context(), nil, sendMessageIn{SessionID: pm.ID, FromSessionID: a.ID, Intent: "question", JobID: jobIDs[a.ID], Text: "工作完成了嗎？"}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "一般詢問保留", func() bool { q, _ := database.ListQueuedMessages(pm.ID); return len(q) == 3 })
	if _, _, err := d.sendMessage(t.Context(), nil, sendMessageIn{SessionID: pm.ID, FromSessionID: a.ID, CompletionJobID: 999999}); err == nil {
		t.Fatal("錯誤 job 不能被吞成成功")
	}
	// 測試結束前清佇列，避免 PM 解除阻塞後把驗證資料跑掉。
	if err := database.ClearQueuedMessages(pm.ID); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowAskSessionToPMRemainsExplicitQuestion(t *testing.T) {
	database, d, _ := guardSocketServer(t)
	pm, err := database.CreateSession("PM", "", t.TempDir(), "default", "fakemcp", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	worker, err := database.CreateSession("worker", "", "", "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.CreateRoom("room", []db.RoomMember{{SessionID: pm.ID, Role: db.RoomRolePM}, {SessionID: worker.ID, Role: db.RoomRoleWorker}})
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"", worker.ID} {
		_, out, err := d.askSession(t.Context(), nil, askSessionIn{SessionID: pm.ID, FromSessionID: source, Text: "Q:完成後的新詢問", TimeoutSec: 5})
		if err != nil || out.TimedOut || out.Text != "reply-to:Q:完成後的新詢問" {
			t.Fatalf("ask_session 不能正常詢問：%+v %v", out, err)
		}
	}
}

// 真 MCP schema＋工作室批准：模型自己傳 confirmed／approval_id 不能核准；只有使用者在工作室回答才算。
func TestWorkflowGlobalDeleteRealUserApproval(t *testing.T) {
	database, _, _ := guardSocketServer(t)
	pm, _ := database.CreateSession("PM", "", "", "bypassPermissions", "claude", nil, "agent")
	mk := func(name string) string {
		s, err := database.CreateSession(name, "", "", "default", "claude", nil, "agent")
		if err != nil {
			t.Fatal(err)
		}
		return s.ID
	}
	one, w1, w2, w3 := mk("keep"), mk("w1"), mk("w2"), mk("w3")
	room, err := database.CreateRoom("room", []db.RoomMember{{SessionID: pm.ID, Role: db.RoomRolePM}, {SessionID: one, Role: db.RoomRoleWorker},
		{SessionID: w1, Role: db.RoomRoleWorker}, {SessionID: w2, Role: db.RoomRoleWorker}, {SessionID: w3, Role: db.RoomRoleWorker}})
	if err != nil {
		t.Fatal(err)
	}
	d := deps{db: database}
	srv := httptest.NewServer(NewHTTPHandler(database, nil, d.reg, 0))
	defer srv.Close()
	client, err := gomcp.NewClient(&gomcp.Implementation{Name: "user-approval", Version: "1"}, nil).Connect(t.Context(), &gomcp.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	call := func(name string, args map[string]any) *gomcp.CallToolResult {
		res, err := client.CallTool(t.Context(), &gomcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if !call("delete_session", map[string]any{"session_id": one, "room_id": room.ID, "pm_session_id": pm.ID, "confirmed": true, "approval_id": "forged"}).IsError {
		t.Fatal("模型偽造批准欄位被接受")
	}
	// 名單含 PM、空名單：連批准卡都不該出現。
	for name, ids := range map[string][]string{"含PM": {w1, pm.ID}, "空": {}} {
		if !call("delete_sessions", map[string]any{"session_ids": ids, "room_id": room.ID, "pm_session_id": pm.ID, "expected_version": "x"}).IsError {
			t.Fatalf("批次名單%s被接受", name)
		}
		if ws.PendingOperationApproval(room.ID) != nil {
			t.Fatalf("批次名單%s仍產生批准卡", name)
		}
	}
	board, err := database.RoomBoard(room.ID)
	if err != nil {
		t.Fatal(err)
	}
	answer := func(approve bool) {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if a := ws.PendingOperationApproval(room.ID); a != nil {
				for _, id := range []string{w1, w2, w3, one} {
					if _, err := database.GetSession(id); err != nil {
						t.Fatal("使用者批准前已刪除")
					}
				}
				if err := ws.AnswerOperationApproval(room.ID, a.ID, approve); err != nil {
					t.Fatal(err)
				}
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("工作室沒有出現批准卡")
	}
	// 單筆：使用者取消 → 不刪。
	res := make(chan *gomcp.CallToolResult, 1)
	go func() {
		res <- call("delete_session", map[string]any{"session_id": one, "room_id": room.ID, "pm_session_id": pm.ID, "expected_version": board.Version})
	}()
	answer(false)
	if r := <-res; !r.IsError {
		t.Fatal("使用者取消仍回成功")
	}
	if _, err := database.GetSession(one); err != nil {
		t.Fatal("取消後資料消失")
	}
	// 批次：使用者批准一次 → 三位一起刪，名單外的留下。
	board, _ = database.RoomBoard(room.ID)
	go func() {
		res <- call("delete_sessions", map[string]any{"session_ids": []string{w3, w1, w2}, "room_id": room.ID, "pm_session_id": pm.ID, "expected_version": board.Version})
	}()
	answer(true)
	select {
	case r := <-res:
		if r.IsError {
			t.Fatalf("批次批准失敗：%+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("批次刪除未完成")
	}
	for _, id := range []string{w1, w2, w3} {
		if _, err := database.GetSession(id); err == nil {
			t.Fatal("批次目標仍存在")
		}
	}
	for _, id := range []string{pm.ID, one} {
		if _, err := database.GetSession(id); err != nil {
			t.Fatal("名單外成員被刪", err)
		}
	}
}
