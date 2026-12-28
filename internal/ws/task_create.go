package ws

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/gitinfo"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/taskrules"
)

const (
	taskTitleMaxRunes = 100
	taskGoalMaxRunes  = 4000
)

var (
	ErrTaskTitleEmpty   = errors.New("請輸入任務標題")
	ErrTaskTitleLong    = errors.New("任務標題最多 100 個字")
	ErrTaskGoalLong     = errors.New("目標最多 4000 個字")
	ErrTaskNeedWorkDir  = errors.New("請選擇資料夾")
	ErrTaskNeedAgent    = errors.New("請使用使用者指定的 agent，或空間設定的預設值")
	ErrTaskParentMiss   = errors.New("父任務不存在")
	ErrTaskParentRoom   = errors.New("父任務不在這個空間")
	ErrTaskManagerAgent = errors.New("總管不能自己挑 agent 或模型")
)

// TaskAgentUnavailableError 表示這個 agent 目前不能建立任務。
type TaskAgentUnavailableError struct {
	Reason string
}

func (e TaskAgentUnavailableError) Error() string {
	if strings.TrimSpace(e.Reason) != "" {
		return e.Reason
	}
	return "不支援的 agent_type"
}

// CreateRoomTaskInput 是建立任務的共用輸入。Specified 記錄請求實際帶了哪些欄位，繼承時才分得出「沒寫」與「寫成空值」。
type CreateRoomTaskInput struct {
	Title, Goal, UserText                    string
	AgentType, Model, Effort, PermissionMode string
	WorkDir, Branch, ParentID                string
	ParallelOK                               bool
	CreatedBy                                string
	Specified                                map[string]struct{}
	FromManager                              bool
}

type taskDefaults struct {
	AgentType      string `json:"agent_type"`
	Model          string `json:"model"`
	Effort         string `json:"effort"`
	PermissionMode string `json:"permission_mode"`
	WorkDir        string `json:"work_dir"`
	Branch         string `json:"branch"`
}

// CreateRoomTask 建立任務會話與資料列。呼叫端負責驗證空間模式，並在成功後排程。
func CreateRoomTask(database *db.DB, roomID string, in CreateRoomTaskInput) (*db.Task, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, ErrTaskTitleEmpty
	}
	if utf8.RuneCountInString(title) > taskTitleMaxRunes {
		return nil, ErrTaskTitleLong
	}
	goal := strings.TrimSpace(in.Goal)
	if utf8.RuneCountInString(goal) > taskGoalMaxRunes {
		return nil, ErrTaskGoalLong
	}
	settings, err := resolveCreateSettings(database, roomID, in)
	if err != nil {
		return nil, err
	}
	userText := strings.TrimSpace(in.UserText)
	if userText == "" {
		userText = goal
	}
	session, err := createTaskSession(database, roomID, settings)
	if err != nil {
		return nil, err
	}
	createdBy := strings.TrimSpace(in.CreatedBy)
	if createdBy == "" {
		createdBy = db.TaskCreatedByUser
	}
	task, err := database.CreateTask(db.Task{
		RoomID: roomID, ParentID: settings.ParentID, SessionID: session.ID,
		Title: title, Goal: goal, UserText: userText, AgentType: settings.AgentType,
		Model: settings.Model, Effort: settings.Effort,
		PermissionMode: settings.PermissionMode, WorkDir: settings.WorkDir, Branch: settings.Branch, ParallelOK: in.ParallelOK,
		Phase: taskrules.PhaseQueued, CreatedBy: createdBy,
	})
	if err != nil {
		_ = database.DeleteSession(session.ID)
		return nil, err
	}
	if err := database.SetSessionTaskID(session.ID, task.ID); err != nil {
		return nil, err
	}
	if err := database.AddTaskMember(task.ID, session.ID, settings.AgentType, task.Model); err != nil {
		return nil, err
	}
	NotifyTasksChanged(roomID, task.ID)
	fresh, err := database.GetTask(task.ID)
	if err != nil {
		return task, nil
	}
	return fresh, nil
}

type createTaskSettings struct {
	ParentID, AgentType, Model, Effort, PermissionMode, WorkDir, Branch string
}

func resolveCreateSettings(database *db.DB, roomID string, in CreateRoomTaskInput) (createTaskSettings, error) {
	parent, err := parentTaskForCreate(database, roomID, in.ParentID)
	if err != nil {
		return createTaskSettings{}, err
	}
	live := parentLiveSettings(database, parent)
	defaults := readTaskDefaults(database, roomID)
	keys := in.Specified
	if keys == nil {
		keys = specifiedFromInput(in)
	}
	agentType := inheritCreateField(parent, keys, "agent_type", in.AgentType, live.AgentType)
	if agentType == "" {
		agentType = strings.TrimSpace(defaults.AgentType)
	}
	if agentType == "" {
		if in.FromManager {
			return createTaskSettings{}, ErrTaskNeedAgent
		}
		agentType = agent.TypeClaude
	}
	if in.FromManager {
		if err := managerAgentAllowed(in, keys, defaults, parent, agentType); err != nil {
			return createTaskSettings{}, err
		}
	}
	if !agent.CanCreate(agentType) {
		reason := agent.CreateDisabledReason(agentType)
		if reason == "" {
			reason = "不支援的 agent_type"
		}
		return createTaskSettings{}, TaskAgentUnavailableError{Reason: reason}
	}
	agentChanged := parent != nil && agentType != strings.TrimSpace(live.AgentType)
	workDir := inheritCreateField(parent, keys, "work_dir", in.WorkDir, live.WorkDir)
	if workDir == "" {
		workDir = strings.TrimSpace(defaults.WorkDir)
	}
	if workDir == "" {
		return createTaskSettings{}, ErrTaskNeedWorkDir
	}
	workDirChanged := parent != nil && workDir != strings.TrimSpace(live.WorkDir)
	perm := inheritCreateField(parent, keys, "permission_mode", in.PermissionMode, live.PermissionMode)
	if perm == "" {
		perm = strings.TrimSpace(defaults.PermissionMode)
	}
	if perm == "" {
		perm = "default"
	}
	if _, specified := keys["permission_mode"]; !specified || in.FromManager {
		perm = agent.NormalizePermissionMode(agentType, perm)
	}
	if in.FromManager {
		perm = capManagerTaskPermission(database, roomID, agentType, perm)
	}
	effort := inheritCreateField(parent, keys, "effort", in.Effort, live.Effort)
	model := inheritCreateField(parent, keys, "model", in.Model, live.Model)
	if parent == nil {
		if _, specified := keys["model"]; !specified && model == "" && defaultSettingsApply(agentType, defaults) {
			model = strings.TrimSpace(defaults.Model)
		}
		if _, specified := keys["effort"]; !specified && effort == "" && defaultSettingsApply(agentType, defaults) {
			effort = strings.TrimSpace(defaults.Effort)
		}
	}
	if agentChanged {
		if _, specified := keys["effort"]; !specified {
			effort = ""
		}
		if _, specified := keys["model"]; !specified {
			model = ""
		}
	}
	if agentType == agent.TypeCursor {
		effort = ""
	}
	branch := inheritCreateField(parent, keys, "branch", in.Branch, live.Branch)
	if workDirChanged {
		if _, specified := keys["branch"]; !specified {
			branch = ""
		}
	}
	if branch == "" {
		if b, ok := gitinfo.Branch(workDir); ok {
			branch = b
		}
	}
	parentID := ""
	if parent != nil {
		parentID = parent.ID
	}
	return createTaskSettings{
		ParentID: parentID, AgentType: agentType, Model: model, Effort: strings.TrimSpace(effort),
		PermissionMode: perm, WorkDir: workDir, Branch: branch,
	}, nil
}

func createTaskSession(database *db.DB, roomID string, settings createTaskSettings) (*db.Session, error) {
	name, err := database.NextTaskSessionName(roomID, settings.AgentType)
	if err != nil {
		return nil, err
	}
	session, err := CreateSession(database, db.Session{
		Name: name, WorkDir: settings.WorkDir, PermissionMode: settings.PermissionMode, AgentType: settings.AgentType,
	})
	if err != nil {
		return nil, err
	}
	if settings.Model != "" {
		if err := database.UpdateModel(session.ID, settings.Model); err != nil {
			_ = database.DeleteSession(session.ID)
			return nil, err
		}
	}
	if settings.Effort != "" {
		if err := database.UpdateEffort(session.ID, settings.Effort); err != nil {
			_ = database.DeleteSession(session.ID)
			return nil, err
		}
	}
	return session, nil
}

func specifiedFromInput(in CreateRoomTaskInput) map[string]struct{} {
	keys := map[string]struct{}{}
	add := func(key, value string) {
		if strings.TrimSpace(value) != "" {
			keys[key] = struct{}{}
		}
	}
	add("agent_type", in.AgentType)
	add("model", in.Model)
	add("effort", in.Effort)
	add("permission_mode", in.PermissionMode)
	add("work_dir", in.WorkDir)
	add("branch", in.Branch)
	return keys
}

func readTaskDefaults(database *db.DB, roomID string) taskDefaults {
	_, raw, err := database.RoomMode(roomID)
	if err != nil {
		return taskDefaults{}
	}
	var out taskDefaults
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func managerAgentAllowed(in CreateRoomTaskInput, keys map[string]struct{}, defaults taskDefaults, parent *db.Task, agentType string) error {
	if parent != nil {
		return nil
	}
	if _, ok := keys["agent_type"]; ok {
		return nil
	}
	if strings.TrimSpace(defaults.AgentType) != "" && agentType == strings.TrimSpace(defaults.AgentType) {
		return nil
	}
	if strings.TrimSpace(in.AgentType) == "" && strings.TrimSpace(defaults.AgentType) == "" {
		return ErrTaskNeedAgent
	}
	return nil
}

func defaultSettingsApply(agentType string, defaults taskDefaults) bool {
	want := strings.TrimSpace(defaults.AgentType)
	if want == "" {
		return agentType == agent.TypeClaude
	}
	return agentType == want
}

func capManagerTaskPermission(database *db.DB, roomID, taskAgent, requested string) string {
	managerAgent, managerMode := managerSessionPermission(database, roomID)
	return capPermissionToManager(taskAgent, requested, managerAgent, managerMode)
}

func managerSessionPermission(database *db.DB, roomID string) (string, string) {
	pm, err := database.RoomPM(roomID)
	if err != nil || strings.TrimSpace(pm) == "" {
		return agent.TypeClaude, "default"
	}
	session, err := database.GetSession(pm)
	if err != nil || session == nil {
		return agent.TypeClaude, "default"
	}
	agentType := strings.TrimSpace(session.AgentType)
	if agentType == "" {
		agentType = agent.TypeClaude
	}
	mode := strings.TrimSpace(session.PermissionMode)
	if mode == "" {
		mode = "default"
	}
	return agentType, agent.NormalizePermissionMode(agentType, mode)
}

func permissionSkipAuth(mode string) bool {
	return mode == "bypassPermissions" || mode == "yolo"
}

func permissionRank(mode string) int {
	switch strings.TrimSpace(mode) {
	case "bypassPermissions", "yolo":
		return 3
	case "auto":
		return 2
	case "acceptEdits", "plan":
		return 1
	default:
		return 0
	}
}

func capPermissionToManager(taskAgent, requested, managerAgent, managerMode string) string {
	requested = agent.NormalizePermissionMode(taskAgent, requested)
	managerMode = agent.NormalizePermissionMode(managerAgent, managerMode)
	if permissionSkipAuth(managerMode) {
		return requested
	}
	if permissionSkipAuth(requested) {
		if capped := agent.NormalizePermissionMode(taskAgent, managerMode); !permissionSkipAuth(capped) && capped == managerMode {
			return capped
		}
		return "default"
	}
	if permissionRank(requested) > permissionRank(managerMode) {
		if capped := agent.NormalizePermissionMode(taskAgent, managerMode); permissionRank(capped) <= permissionRank(managerMode) {
			return capped
		}
		return "default"
	}
	return requested
}

func parentTaskForCreate(database *db.DB, roomID, parentID string) (*db.Task, error) {
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		return nil, nil
	}
	parent, err := database.GetTask(parentID)
	if errors.Is(err, db.ErrTaskNotFound) {
		return nil, ErrTaskParentMiss
	}
	if err != nil {
		return nil, err
	}
	if parent.RoomID != roomID {
		return nil, ErrTaskParentRoom
	}
	return parent, nil
}

func inheritCreateField(parent *db.Task, keys map[string]struct{}, key, value, parentValue string) string {
	value = strings.TrimSpace(value)
	if parent == nil {
		return value
	}
	if _, ok := keys[key]; ok {
		return value
	}
	return strings.TrimSpace(parentValue)
}

type parentLiveSettingsValues struct {
	AgentType, Model, Effort, PermissionMode, WorkDir, Branch string
}

func parentLiveSettings(database *db.DB, parent *db.Task) parentLiveSettingsValues {
	if parent == nil {
		return parentLiveSettingsValues{}
	}
	out := parentLiveSettingsValues{
		AgentType: parent.AgentType, Model: parent.Model, Effort: parent.Effort,
		PermissionMode: parent.PermissionMode, WorkDir: parent.WorkDir, Branch: parent.Branch,
	}
	if parent.SessionID == "" {
		return out
	}
	session, err := database.GetSession(parent.SessionID)
	if err != nil || session == nil {
		return out
	}
	if session.AgentType != "" {
		out.AgentType = session.AgentType
	}
	out.Model = session.Model
	out.Effort = session.Effort
	if session.PermissionMode != "" {
		out.PermissionMode = session.PermissionMode
	}
	return out
}
