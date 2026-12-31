package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

// TasksHandler 提供任務空間的列表、建立與狀態操作。
type TasksHandler struct {
	db *db.DB
	// Kick 在任務建立或狀態改變後排程並喚醒會話；未接線時只寫資料庫。
	Kick func()
	// OnSharesRevoked 在刪除任務會話而撤銷其分享後呼叫（用來踢掉訪客連線）；可為 nil。
	OnSharesRevoked func(shareIDs []int64)
}

func NewTasksHandler(database *db.DB) *TasksHandler {
	return &TasksHandler{db: database}
}

type taskCreateBody struct {
	Title          string `json:"title"`
	Goal           string `json:"goal"`
	UserText       string `json:"user_text"`
	AgentType      string `json:"agent_type"`
	Model          string `json:"model"`
	Effort         string `json:"effort"`
	PermissionMode string `json:"permission_mode"`
	WorkDir        string `json:"work_dir"`
	Branch         string `json:"branch"`
	ParentID       string `json:"parent_id"`
	ParallelOK     bool   `json:"parallel_ok"`
}

type taskActionBody struct {
	Revision *int `json:"revision"`
}

func (h *TasksHandler) List(c *fiber.Ctx) error {
	roomID := c.Params("id")
	if _, err := h.db.GetRoom(roomID); err != nil {
		return taskRoomErr(c, err)
	}
	tasks, err := h.db.ListRoomTasks(roomID)
	if err != nil {
		return tasksInternal(c, "list", err)
	}
	open, err := h.db.ListOpenTaskRoomSessions(roomID)
	if err != nil {
		return tasksInternal(c, "list", err)
	}
	unread := make(map[string]int, len(open))
	for _, row := range open {
		unread[row.TaskID] = row.UnreadCount
	}
	out := make([]fiber.Map, 0, len(tasks))
	for _, task := range tasks {
		item, err := h.taskJSON(task, false)
		if err != nil {
			return tasksInternal(c, "list", err)
		}
		item["unread_count"] = unread[task.ID]
		out = append(out, item)
	}
	stats, err := taskRoomStatsByID(h.db, roomID)
	if err != nil {
		return tasksInternal(c, "list", err)
	}
	attention := stats[roomID]
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"tasks": out, "needs_you": attention.NeedsYou, "unread": attention.Unread})
}

func (h *TasksHandler) Create(c *fiber.Ctx) error {
	roomID := c.Params("id")
	room, err := h.db.GetRoom(roomID)
	if err != nil {
		return taskRoomErr(c, err)
	}
	if room.Mode != db.RoomModeTasks {
		return jsonErr(c, 400, db.ErrTaskRoomMode.Error())
	}
	var body taskCreateBody
	if err := c.BodyParser(&body); err != nil {
		return jsonErr(c, 400, "無效的主題資料")
	}
	if err := forbidAgentRaise(c, body.AgentType, body.PermissionMode, nil); err != nil {
		return err
	}
	task, err := ws.CreateRoomTask(h.db, roomID, ws.CreateRoomTaskInput{
		Title: body.Title, Goal: body.Goal, UserText: body.UserText, AgentType: body.AgentType,
		Model: body.Model, Effort: body.Effort, PermissionMode: body.PermissionMode,
		WorkDir: body.WorkDir, Branch: body.Branch, ParentID: body.ParentID, ParallelOK: body.ParallelOK,
		CreatedBy: db.TaskCreatedByUser, Specified: jsonObjectKeys(c.Body()),
	})
	if err != nil {
		return taskCreateErr(c, err)
	}
	h.kick()
	item, err := h.taskJSON(task, true)
	if err != nil {
		return tasksInternal(c, "create", err)
	}
	return c.Status(201).JSON(item)
}

func (h *TasksHandler) Get(c *fiber.Ctx) error {
	task, err := h.db.GetTask(c.Params("id"))
	if err != nil {
		return taskErr(c, err)
	}
	item, err := h.taskJSON(task, true)
	if err != nil {
		return tasksInternal(c, "get", err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(item)
}

func (h *TasksHandler) Cancel(c *fiber.Ctx) error {
	return h.changePhase(c, "cancel")
}

func (h *TasksHandler) Done(c *fiber.Ctx) error {
	return h.changePhase(c, "done")
}

func (h *TasksHandler) Reopen(c *fiber.Ctx) error {
	return h.changePhase(c, "reopen")
}

// Delete DELETE /tasks/:id：刪任務與任務對話。工作資料夾裡的檔案不動。
func (h *TasksHandler) Delete(c *fiber.Ctx) error {
	if agent, _ := c.Locals("mcp_agent").(bool); agent {
		return c.Status(403).JSON(fiber.Map{"error": "agent 不可借一般刪除 API 放行；請用 delete_session 並取得使用者確認"})
	}
	task, err := h.db.GetTask(c.Params("id"))
	if err != nil {
		return taskErr(c, err)
	}
	// 排隊中的先改成停止，避免等收尾時排程把它啟動。若剛好已被排程啟動，改讀最新 session 再中斷。
	task, err = ws.StopQueuedTaskForDelete(h.db, task)
	if err != nil {
		return taskErr(c, err)
	}
	if err := ws.InterruptTaskSessionAndWait(c.UserContext(), h.db, task.SessionID); err != nil {
		return jsonErr(c, 409, err.Error())
	}
	revokeTaskSessionShares(h.db, task.SessionID, h.OnSharesRevoked)
	if err := h.db.DeleteTask(task.ID); err != nil {
		return taskErr(c, err)
	}
	ws.NotifyTasksChanged(task.RoomID, task.ID)
	ws.NotifySessionsChanged()
	h.kick()
	return c.SendStatus(204)
}

func (h *TasksHandler) changePhase(c *fiber.Ctx, action string) error {
	task, err := h.db.GetTask(c.Params("id"))
	if err != nil {
		return taskErr(c, err)
	}
	revision, ok := readTaskRevision(c)
	if !ok {
		return jsonErr(c, 400, "請提供 revision")
	}
	if revision != task.Revision {
		return jsonErr(c, 409, db.ErrTaskRevision.Error())
	}
	next, err := nextTaskPhase(task.Phase, action)
	if err != nil {
		return jsonErr(c, 409, err.Error())
	}
	if err := taskrules.Transition(task.Phase, next); err != nil {
		return jsonErr(c, 409, "目前狀態不能做這個操作")
	}
	updated, err := h.db.UpdateTaskPhaseCAS(task.ID, revision, next)
	if err != nil {
		return taskErr(c, err)
	}
	if action == "cancel" || action == "done" {
		ws.InterruptTaskSession(h.db, task.SessionID)
	}
	switch action {
	case "cancel", "done":
		_ = h.db.MarkTaskMembersLeft(task.ID)
	case "reopen":
		_ = h.db.RejoinTaskMembers(task.ID)
		if task.Phase == taskrules.PhaseStopped {
			_ = h.db.ClearTaskResult(task.ID)
			if task.SessionID != "" {
				_ = h.db.SetQueuePaused(task.SessionID, false)
			}
			if fresh, err := h.db.GetTask(task.ID); err == nil {
				updated = fresh
			}
		}
	}
	ws.NotifyTasksChanged(updated.RoomID, updated.ID)
	h.kick()
	item, err := h.taskJSON(updated, true)
	if err != nil {
		return tasksInternal(c, action, err)
	}
	return c.JSON(item)
}

func nextTaskPhase(phase, action string) (string, error) {
	switch action {
	case "cancel":
		return taskrules.PhaseStopped, nil
	case "done":
		if phase == taskrules.PhaseStopped {
			return taskrules.PhaseDone, taskrules.ErrIllegalTransition
		}
		return taskrules.PhaseDone, nil
	case "reopen":
		if phase == taskrules.PhaseStopped {
			return taskrules.PhaseQueued, nil
		}
		return taskrules.PhaseActive, nil
	default:
		return "", errors.New("未知的主題操作")
	}
}

func readTaskRevision(c *fiber.Ctx) (int, bool) {
	var body taskActionBody
	if len(c.Body()) == 0 {
		return 0, false
	}
	if err := json.Unmarshal(c.Body(), &body); err != nil || body.Revision == nil {
		return 0, false
	}
	return *body.Revision, true
}

func (h *TasksHandler) taskJSON(task *db.Task, detail bool) (fiber.Map, error) {
	status := db.SessionStatusIdle
	var session *db.Session
	closed := task.Phase == taskrules.PhaseDone || task.Phase == taskrules.PhaseStopped
	if task.SessionID != "" && (detail || !closed) {
		s, err := h.db.GetSession(task.SessionID)
		if err == nil {
			session = s
			status = s.Status
			if b, ok := gitinfo.Branch(s.WorkDir); ok {
				s.GitBranch = b
			}
		}
	}
	state := taskrules.ScreenState(task.Phase, status, strings.TrimSpace(task.ResultText) != "")
	out := fiber.Map{
		"id": task.ID, "room_id": task.RoomID, "parent_id": task.ParentID, "session_id": task.SessionID,
		"title": task.Title, "goal": task.Goal, "user_text": task.UserText, "agent_type": task.AgentType,
		"model": task.Model, "effort": task.Effort, "permission_mode": task.PermissionMode,
		"work_dir": task.WorkDir, "branch": task.Branch, "parallel_ok": task.ParallelOK,
		"phase": task.Phase, "state": state, "revision": task.Revision, "result_text": task.ResultText,
		"result_at": task.ResultAt, "created_by": task.CreatedBy, "created_at": task.CreatedAt, "updated_at": task.UpdatedAt,
	}
	if preview := ws.TaskAttentionPreview(h.db, session, state, task.ResultText); preview != "" {
		out["attention_preview"] = preview
	}
	members, err := h.db.ListTaskMembers(task.ID)
	if err != nil {
		return nil, err
	}
	agents := make([]fiber.Map, 0, len(members))
	for _, m := range members {
		modelName := m.Model
		agentType := m.AgentType
		status := ""
		if m.LeftAt == "" && m.SessionID != "" {
			if live, err := h.db.GetSession(m.SessionID); err == nil {
				modelName = live.Model
				if live.AgentType != "" {
					agentType = live.AgentType
				}
				status = live.Status
			}
		}
		item := fiber.Map{"session_id": m.SessionID, "agent_type": agentType, "model": modelName, "joined_at": m.JoinedAt}
		if status != "" {
			item["status"] = status
		}
		if m.LeftAt != "" {
			item["left_at"] = m.LeftAt
		}
		agents = append(agents, item)
	}
	out["agents"] = agents
	if detail && session != nil {
		out["session"] = session
	}
	return out, nil
}

func (h *TasksHandler) kick() {
	if h.Kick != nil {
		h.Kick()
	}
}

func revokeTaskSessionShares(database *db.DB, sessionID string, onRevoked func([]int64)) {
	if database == nil || sessionID == "" {
		return
	}
	shareIDs, err := database.RevokeSharesBySession(sessionID)
	if err != nil || len(shareIDs) == 0 {
		return
	}
	if onRevoked != nil {
		onRevoked(shareIDs)
		return
	}
	for _, id := range shareIDs {
		ws.KickShare(id)
	}
}

func jsonObjectKeys(body []byte) map[string]struct{} {
	out := map[string]struct{}{}
	if len(body) == 0 {
		return out
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return out
	}
	for key := range raw {
		out[key] = struct{}{}
	}
	return out
}

func taskCreateErr(c *fiber.Ctx, err error) error {
	var unavailable ws.TaskAgentUnavailableError
	switch {
	case errors.Is(err, ws.ErrTaskTitleEmpty), errors.Is(err, ws.ErrTaskTitleLong), errors.Is(err, ws.ErrTaskGoalLong),
		errors.Is(err, ws.ErrTaskNeedWorkDir), errors.Is(err, ws.ErrTaskNeedAgent), errors.Is(err, ws.ErrTaskParentMiss),
		errors.Is(err, ws.ErrTaskParentRoom), errors.Is(err, ws.ErrTaskManagerAgent):
		return jsonErr(c, 400, err.Error())
	case errors.As(err, &unavailable):
		return jsonErr(c, 400, err.Error())
	}
	return tasksInternal(c, "create", err)
}

func taskRoomErr(c *fiber.Ctx, err error) error {
	if errors.Is(err, db.ErrRoomNotFound) {
		return jsonErr(c, 404, err.Error())
	}
	return tasksInternal(c, "room", err)
}

func taskErr(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, db.ErrTaskNotFound):
		return jsonErr(c, 404, err.Error())
	case errors.Is(err, db.ErrTaskRevision):
		return jsonErr(c, 409, err.Error())
	}
	return tasksInternal(c, "task", err)
}

func tasksInternal(c *fiber.Ctx, op string, err error) error {
	slog.Warn("[tasks] 未預期的錯誤", "op", op, "err", err)
	return jsonErr(c, 500, "主題操作失敗")
}
