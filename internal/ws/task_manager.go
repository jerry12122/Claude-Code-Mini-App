package ws

import (
	"encoding/json"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

const taskManagerName = "總管"

const taskManagerNote = `你是這個任務空間的總管。
- 用 create_task 派工（全域 MCP 則是 room_create_task）。建好就結束這一輪，不要等待、不要輪詢任務結果。
- 只能使用使用者在訊息裡指定的 agent 與模型，或空間設定的預設值。不要自己挑。沒有指定時先問使用者。
- 結果會由系統合併後送回。看到結果後回使用者或再派工，然後結束。
- 不要使用 ask_session、send_message 去等任務，也沒有這類阻塞工具可用。
- 使用者也可以自己用新增任務對話框建任務，不必經過你。`

// EnsureTaskRoomManager 讓任務空間有一位總管。沒指定時自動建立普通會話並設成 pm。
func EnsureTaskRoomManager(database *db.DB, roomID string) (string, error) {
	if database == nil || strings.TrimSpace(roomID) == "" {
		return "", db.ErrRoomNotFound
	}
	mode, defaults, err := database.RoomMode(roomID)
	if err != nil {
		return "", err
	}
	if mode != db.RoomModeTasks {
		return "", db.ErrTaskRoomMode
	}
	if pm, err := database.RoomPM(roomID); err == nil && pm != "" {
		return pm, nil
	}
	var parsed taskDefaults
	_ = json.Unmarshal([]byte(defaults), &parsed)
	agentType := strings.TrimSpace(parsed.AgentType)
	if agentType == "" || !agent.CanCreate(agentType) {
		agentType = agent.TypeClaude
	}
	session, err := CreateSession(database, db.Session{
		Name: taskManagerName, WorkDir: strings.TrimSpace(parsed.WorkDir),
		PermissionMode: "default", AgentType: agentType,
	})
	if err != nil {
		return "", err
	}
	if model := strings.TrimSpace(parsed.Model); model != "" {
		_ = database.UpdateModel(session.ID, model)
	}
	if effort := strings.TrimSpace(parsed.Effort); effort != "" && agentType != agent.TypeCursor {
		_ = database.UpdateEffort(session.ID, effort)
	}
	if perm := strings.TrimSpace(parsed.PermissionMode); perm != "" {
		_ = database.UpdatePermissionMode(session.ID, agent.NormalizePermissionMode(agentType, perm))
	}
	members := []db.RoomMember{{SessionID: session.ID, Role: db.RoomRolePM}}
	if err := database.UpdateRoom(roomID, nil, &members); err != nil {
		_ = database.DeleteSession(session.ID)
		return "", err
	}
	return session.ID, nil
}

// EnsureAllTaskRoomManagers 在啟動時替既有任務空間補上總管。
func EnsureAllTaskRoomManagers(database *db.DB) error {
	ids, err := database.ListTaskRoomIDs()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := EnsureTaskRoomManager(database, id); err != nil {
			return err
		}
	}
	return nil
}

func withTaskManagerCore(database *db.DB, sessionID string, userMsgID int64, prompt string) string {
	if userMsgID <= 0 || database == nil {
		return prompt
	}
	roomID, err := database.RoomForPM(sessionID)
	if err != nil {
		return prompt
	}
	mode, _, err := database.RoomMode(roomID)
	if err != nil || mode != db.RoomModeTasks {
		return prompt
	}
	return taskManagerNote + "\n\n" + prompt
}

func isTaskRoomPM(database *db.DB, sessionID string) bool {
	if database == nil {
		return false
	}
	roomID, err := database.RoomForPM(sessionID)
	if err != nil {
		return false
	}
	mode, _, err := database.RoomMode(roomID)
	return err == nil && mode == db.RoomModeTasks
}
