package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
)

const (
	taskTitleMaxRunes = 100
	taskGoalMaxRunes  = 4000
)

// TasksHandler 提供任務空間的列表、建立與狀態操作。
type TasksHandler struct {
	db *db.DB
	// Kick 在任務建立或狀態改變後排程並喚醒會話；未接線時只寫資料庫。
	Kick func()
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
	out := make([]fiber.Map, 0, len(tasks))
	needsYou, unread := 0, 0
	for _, task := range tasks {
		item, err := h.taskJSON(task, false)
		if err != nil {
			return tasksInternal(c, "list", err)
		}
		switch item["state"] {
		case taskrules.StateNeedsYou:
			needsYou++
		case taskrules.StateResult:
			unread++
		}
		out = append(out, item)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"tasks": out, "needs_you": needsYou, "unread": unread})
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
		return jsonErr(c, 400, "無效的任務資料")
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		return jsonErr(c, 400, "請輸入任務標題")
	}
	if utf8.RuneCountInString(title) > taskTitleMaxRunes {
		return jsonErr(c, 400, "任務標題最多 100 個字")
	}
	goal := strings.TrimSpace(body.Goal)
	if utf8.RuneCountInString(goal) > taskGoalMaxRunes {
		return jsonErr(c, 400, "目標最多 4000 個字")
	}
	agentType := strings.TrimSpace(body.AgentType)
	if agentType == "" {
		agentType = agent.TypeClaude
	}
	if !agent.CanCreate(agentType) {
		reason := agent.CreateDisabledReason(agentType)
		if reason == "" {
			reason = "不支援的 agent_type"
		}
		return jsonErr(c, 400, reason)
	}
	workDir := strings.TrimSpace(body.WorkDir)
	if workDir == "" {
		return jsonErr(c, 400, "請選擇資料夾")
	}
	perm := strings.TrimSpace(body.PermissionMode)
	if perm == "" {
		perm = "default"
	}
	effort := body.Effort
	if agentType == agent.TypeCursor {
		effort = ""
	}
	userText := strings.TrimSpace(body.UserText)
	if userText == "" {
		userText = goal
	}
	branch := strings.TrimSpace(body.Branch)
	if branch == "" {
		if b, ok := gitinfo.Branch(workDir); ok {
			branch = b
		}
	}
	name, err := h.db.NextTaskSessionName(roomID, agentType)
	if err != nil {
		return tasksInternal(c, "create", err)
	}
	session, err := ws.CreateSession(h.db, db.Session{
		Name: name, WorkDir: workDir, PermissionMode: perm, AgentType: agentType,
	})
	if err != nil {
		return jsonErr(c, 400, err.Error())
	}
	if model := strings.TrimSpace(body.Model); model != "" {
		if err := h.db.UpdateModel(session.ID, model); err != nil {
			_ = h.db.DeleteSession(session.ID)
			return tasksInternal(c, "create", err)
		}
	}
	if effort := strings.TrimSpace(effort); effort != "" {
		if err := h.db.UpdateEffort(session.ID, effort); err != nil {
			_ = h.db.DeleteSession(session.ID)
			return tasksInternal(c, "create", err)
		}
	}
	task, err := h.db.CreateTask(db.Task{
		RoomID: roomID, ParentID: strings.TrimSpace(body.ParentID), SessionID: session.ID,
		Title: title, Goal: goal, UserText: userText, AgentType: agentType,
		Model: strings.TrimSpace(body.Model), Effort: strings.TrimSpace(effort),
		PermissionMode: perm, WorkDir: workDir, Branch: branch, ParallelOK: body.ParallelOK,
		Phase: taskrules.PhaseQueued, CreatedBy: db.TaskCreatedByUser,
	})
	if err != nil {
		_ = h.db.DeleteSession(session.ID)
		return tasksInternal(c, "create", err)
	}
	if err := h.db.SetSessionTaskID(session.ID, task.ID); err != nil {
		return tasksInternal(c, "create", err)
	}
	if err := h.db.AddTaskMember(task.ID, session.ID, agentType, task.Model); err != nil {
		return tasksInternal(c, "create", err)
	}
	ws.NotifyTasksChanged(roomID, task.ID)
	h.kick()
	fresh, err := h.db.GetTask(task.ID)
	if err != nil {
		return tasksInternal(c, "create", err)
	}
	item, err := h.taskJSON(fresh, true)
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
		return "", errors.New("未知的任務操作")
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
	if task.SessionID != "" {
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
	members, err := h.db.ListTaskMembers(task.ID)
	if err != nil {
		return nil, err
	}
	agents := make([]fiber.Map, 0, len(members))
	for _, m := range members {
		item := fiber.Map{"session_id": m.SessionID, "agent_type": m.AgentType, "model": m.Model, "joined_at": m.JoinedAt}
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
	return jsonErr(c, 500, "任務操作失敗")
}
