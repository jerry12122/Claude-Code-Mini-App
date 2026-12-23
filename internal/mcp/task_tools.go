package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/ws"
	gomcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type taskCreateIn struct {
	RoomID         string `json:"room_id,omitempty"`
	Title          string `json:"title" jsonschema:"任務標題，必填"`
	Goal           string `json:"goal,omitempty"`
	UserText       string `json:"user_text,omitempty" jsonschema:"使用者原話；空白時用目標"`
	AgentType      string `json:"agent_type,omitempty" jsonschema:"只能填使用者指定或空間預設的 agent，不要自己挑"`
	Model          string `json:"model,omitempty" jsonschema:"只能填使用者指定或空間預設的模型，不要自己挑"`
	Effort         string `json:"effort,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty" jsonschema:"沒帶時沿用父任務或空間預設；結果不會高於總管目前的權限"`
	WorkDir        string `json:"work_dir,omitempty"`
	Branch         string `json:"branch,omitempty"`
	ParentID       string `json:"parent_id,omitempty"`
	ParallelOK     bool   `json:"parallel_ok,omitempty"`
}

type taskLookupIn struct {
	RoomID string `json:"room_id,omitempty"`
	TaskID string `json:"task_id,omitempty"`
}

type createdTaskOut struct {
	TaskID string `json:"task_id"`
}

func registerTaskTools(s *gomcp.Server, database *db.DB, prefix string, scope func(*gomcp.CallToolRequest, string) (string, string, error)) {
	gomcp.AddTool(s, &gomcp.Tool{Name: prefix + "create_task", Description: "在任務空間建立任務並立刻回傳 task_id。不阻塞、不等結果。agent 與模型只能用使用者指定或空間預設值。"}, func(_ context.Context, req *gomcp.CallToolRequest, in taskCreateIn) (*gomcp.CallToolResult, createdTaskOut, error) {
		roomID, _, err := scopeTaskRoom(database, req, scope, in.RoomID)
		if err != nil {
			return nil, createdTaskOut{}, err
		}
		task, err := ws.CreateRoomTask(database, roomID, ws.CreateRoomTaskInput{
			Title: in.Title, Goal: in.Goal, UserText: in.UserText, AgentType: in.AgentType, Model: in.Model,
			Effort: in.Effort, PermissionMode: in.PermissionMode, WorkDir: in.WorkDir, Branch: in.Branch,
			ParentID: in.ParentID, ParallelOK: in.ParallelOK, CreatedBy: db.TaskCreatedByManager, FromManager: true,
		})
		if err != nil {
			return nil, createdTaskOut{}, err
		}
		ws.RequestTaskKick()
		return nil, createdTaskOut{TaskID: task.ID}, nil
	})
	gomcp.AddTool(s, &gomcp.Tool{Name: prefix + "list_tasks", Description: "列出本任務空間的任務與畫面狀態。立刻回傳，不要輪詢等待。"}, func(_ context.Context, req *gomcp.CallToolRequest, in taskLookupIn) (*gomcp.CallToolResult, any, error) {
		roomID, _, err := scopeTaskRoom(database, req, scope, in.RoomID)
		if err != nil {
			return nil, nil, err
		}
		tasks, err := database.ListRoomTasks(roomID)
		if err != nil {
			return nil, nil, err
		}
		items := make([]map[string]any, 0, len(tasks))
		for _, task := range tasks {
			items = append(items, taskToolJSON(database, task, false))
		}
		return taskToolText(map[string]any{"tasks": items})
	})
	gomcp.AddTool(s, &gomcp.Tool{Name: prefix + "get_task", Description: "讀取單一任務的狀態、結論與成員。立刻回傳，不要輪詢等待。"}, func(_ context.Context, req *gomcp.CallToolRequest, in taskLookupIn) (*gomcp.CallToolResult, any, error) {
		roomID, _, err := scopeTaskRoom(database, req, scope, in.RoomID)
		if err != nil {
			return nil, nil, err
		}
		taskID := strings.TrimSpace(in.TaskID)
		if taskID == "" {
			return nil, nil, errors.New("請提供 task_id")
		}
		task, err := database.GetTask(taskID)
		if err != nil {
			return nil, nil, err
		}
		if task.RoomID != roomID {
			return nil, nil, db.ErrTaskNotFound
		}
		return taskToolText(taskToolJSON(database, task, true))
	})
}

func workroomOnlyScope(database *db.DB, scope func(*gomcp.CallToolRequest, string) (string, string, error)) func(*gomcp.CallToolRequest, string) (string, string, error) {
	return func(req *gomcp.CallToolRequest, requested string) (string, string, error) {
		roomID, pm, err := scope(req, requested)
		if err != nil {
			return "", "", err
		}
		mode, _, err := database.RoomMode(roomID)
		if err != nil {
			return "", "", err
		}
		if mode == db.RoomModeTasks {
			return "", "", errors.New("任務空間請用 create_task、list_tasks、get_task，不要用工作室派工工具")
		}
		return roomID, pm, nil
	}
}

func scopeTaskRoom(database *db.DB, req *gomcp.CallToolRequest, scope func(*gomcp.CallToolRequest, string) (string, string, error), requested string) (string, string, error) {
	roomID, pm, err := scope(req, requested)
	if err != nil {
		return "", "", err
	}
	mode, _, err := database.RoomMode(roomID)
	if err != nil {
		return "", "", err
	}
	if mode != db.RoomModeTasks {
		return "", "", db.ErrTaskRoomMode
	}
	if _, err := ws.EnsureTaskRoomManager(database, roomID); err != nil {
		return "", "", err
	}
	return roomID, pm, nil
}

func taskToolJSON(database *db.DB, task *db.Task, detail bool) map[string]any {
	status := db.SessionStatusIdle
	if task.SessionID != "" {
		if session, err := database.GetSession(task.SessionID); err == nil {
			status = session.Status
		}
	}
	out := map[string]any{
		"id": task.ID, "title": task.Title, "goal": task.Goal, "phase": task.Phase,
		"state":      taskrules.ScreenState(task.Phase, status, strings.TrimSpace(task.ResultText) != ""),
		"agent_type": task.AgentType, "model": task.Model, "session_id": task.SessionID,
		"parent_id": task.ParentID, "work_dir": task.WorkDir, "created_by": task.CreatedBy,
	}
	if detail {
		out["user_text"] = task.UserText
		out["result_text"] = task.ResultText
		out["effort"] = task.Effort
		out["permission_mode"] = task.PermissionMode
		out["branch"] = task.Branch
		out["parallel_ok"] = task.ParallelOK
		if members, err := database.ListTaskMembers(task.ID); err == nil {
			out["agents"] = members
		}
	}
	return out
}

func taskToolText(payload any) (*gomcp.CallToolResult, any, error) {
	content, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	return &gomcp.CallToolResult{Content: []gomcp.Content{&gomcp.TextContent{Text: string(content)}}}, nil, nil
}
