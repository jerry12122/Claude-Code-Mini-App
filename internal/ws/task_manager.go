package ws

import (
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

const taskManagerName = "總管"

func taskManagerNote(roomID string) string {
	return `你是這個主題空間的總管。一件事就是一個主題，一個主題就是一條對話，由一個 agent 從頭做到尾。工具裡的 task 就是主題；跟使用者說話時一律稱「主題」。
- 這個空間的 room_id 是 ` + roomID + `。
- 收到事情先用 list_tasks 看有沒有相關的主題。同一件事的後續（修問題、補測試、改需求、接下一步）用 continue_task 交回原主題，不要另開，也不要把一件事拆成好幾個主題。慢一點沒關係。
- 只有兩種情況用 create_task 開新主題：跟現有主題真的無關，或使用者明說要並行。適合由沒參與的 agent 來看的工作（例如安全審查），先問使用者要不要另開。
- 使用者停止的主題，要使用者說繼續才能用 continue_task。
- 使用者要清掉、收掉或整理做完的主題時，用 finish_tasks 收起，並說明對話都還在、可以重新打開。沒說就不要自己收。永久刪除只能由使用者在介面上做。
- 全域 MCP 的工具名稱前面多了 room_（例如 room_create_task），要帶上這個 room_id。
- 交代完就結束這一輪，不要等待、不要輪詢結果。
- 只能使用使用者在訊息裡指定的 agent 與模型，或空間設定的預設值。不要自己挑。沒有指定時先問使用者。
- 主題權限最高跟你目前的權限一樣。沒帶 permission_mode 時沿用原主題或空間預設，再壓到這個上限。
- 主題標題用白話寫「做完後使用者會得到什麼」，20 字以內，不放代號、編號、檔名或括號補充，細節寫在 goal。例如寫「手機上也能登入」，不要寫「登入 3/4：OAuth callback、session 續期」。
- 回報進度或結果時，當作使用者沒看過主題內容、也不熟技術名詞。只有需要使用者決定，或整件事做完時，開頭才依序寫「現在到哪」「要你決定」「下一步」，各一兩句；沒有要決定的就省略「要你決定」。其他進度用一句話帶過，不列這三項。技術細節放在後面，只留會影響使用者決定的。使用者問問題時先直接回答。
- 結果會由系統合併後送回。看到結果後回使用者，或用 continue_task 接著做，然後結束。
- 不要使用 ask_session、send_message 去等主題，也沒有這類阻塞工具可用。
- 使用者也可以自己新增主題，或直接在主題裡說話，不必經過你。`
}

// EnsureTaskRoomManager 讓任務空間有一位總管。沒指定時自動建立 Claude 普通會話並設成 pm。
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
	session, err := CreateSession(database, db.Session{
		Name: taskManagerName, WorkDir: strings.TrimSpace(parsed.WorkDir),
		PermissionMode: "default", AgentType: agent.TypeClaude,
	})
	if err != nil {
		return "", err
	}
	if model := strings.TrimSpace(parsed.Model); model != "" && managerDefaultModelApplies(parsed) {
		_ = database.UpdateModel(session.ID, model)
	}
	if effort := strings.TrimSpace(parsed.Effort); effort != "" && managerDefaultModelApplies(parsed) {
		_ = database.UpdateEffort(session.ID, effort)
	}
	if perm := strings.TrimSpace(parsed.PermissionMode); perm != "" {
		_ = database.UpdatePermissionMode(session.ID, agent.NormalizePermissionMode(agent.TypeClaude, perm))
	}
	members := []db.RoomMember{{SessionID: session.ID, Role: db.RoomRolePM}}
	if err := database.UpdateRoom(roomID, nil, &members); err != nil {
		_ = database.DeleteSession(session.ID)
		return "", err
	}
	return session.ID, nil
}

func managerDefaultModelApplies(defaults taskDefaults) bool {
	agentType := strings.TrimSpace(defaults.AgentType)
	return agentType == "" || agentType == agent.TypeClaude
}

// EnsureAllTaskRoomManagers 在啟動時替既有任務空間補上總管。單一空間失敗只記 log，其餘繼續。
func EnsureAllTaskRoomManagers(database *db.DB) error {
	ids, err := database.ListTaskRoomIDs()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := EnsureTaskRoomManager(database, id); err != nil {
			slog.Error("[task] 補總管失敗", "room", id, "err", err)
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
	return taskManagerNote(roomID) + "\n\n" + prompt
}
