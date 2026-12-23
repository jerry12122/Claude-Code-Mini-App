package ws

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

const operationApprovalTTL = 5 * time.Minute

// ApprovalTarget 是批准卡上列給使用者看的一個對象。
type ApprovalTarget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// OperationApproval 是工作室畫面上等使用者回答的一張批准卡（只含顯示用資料）。
type OperationApproval struct {
	ID          string           `json:"id"`
	Action      string           `json:"action"`
	RoomID      string           `json:"room_id"`
	PMID        string           `json:"pm_id"`
	Targets     []ApprovalTarget `json:"targets"`
	Consequence string           `json:"consequence"`
	ExpiresAt   string           `json:"expires_at"`
}

type pendingApproval struct {
	view     OperationApproval
	expires  time.Time
	answered bool
	ch       chan bool
}

// 每個工作室同時只有一張待批准卡；回答只走工作室的使用者 REST，沒有 MCP／worker 的入口。
var pendingApprovals = struct {
	sync.Mutex
	m map[string]*pendingApproval
}{m: make(map[string]*pendingApproval)}

// PendingOperationApproval 回傳這個工作室目前等使用者回答的批准卡；沒有就回 nil。
func PendingOperationApproval(roomID string) *OperationApproval {
	pendingApprovals.Lock()
	defer pendingApprovals.Unlock()
	p := pendingApprovals.m[roomID]
	if p == nil || p.view.ID == "" || p.answered || !time.Now().Before(p.expires) {
		return nil
	}
	view := p.view
	view.Targets = append([]ApprovalTarget(nil), p.view.Targets...)
	return &view
}

// AnswerOperationApproval 由使用者在工作室按下批准／取消；id 對不上、已回答或已逾時都不接受。
func AnswerOperationApproval(roomID, id string, approve bool) error {
	pendingApprovals.Lock()
	defer pendingApprovals.Unlock()
	p := pendingApprovals.m[roomID]
	if p == nil || p.view.ID == "" || p.view.ID != id || p.answered || !time.Now().Before(p.expires) {
		return errors.New("此批准已回答或已失效")
	}
	p.answered = true
	p.ch <- approve
	return nil
}

// RequestOperationApproval 在工作室畫面放一張批准卡並等使用者回答，最多五分鐘。
// 沒有任何自動批准：取消、逾時、呼叫端取消都不會回傳可用的批准。
func RequestOperationApproval(ctx context.Context, database *db.DB, action, roomID, pmID, target string, expected ...string) (string, error) {
	p := &pendingApproval{ch: make(chan bool, 1), expires: time.Now().Add(operationApprovalTTL)}
	pendingApprovals.Lock()
	if pendingApprovals.m[roomID] != nil {
		pendingApprovals.Unlock()
		return "", errors.New("此工作室已有待回答的批准；請先在工作室回答後重試")
	}
	pendingApprovals.m[roomID] = p
	pendingApprovals.Unlock()
	release := func() {
		pendingApprovals.Lock()
		if pendingApprovals.m[roomID] == p {
			delete(pendingApprovals.m, roomID)
		}
		pendingApprovals.Unlock()
	}
	defer release()

	id, _, err := database.RequestOperationApproval(action, roomID, pmID, target, expected...)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, operationApprovalTTL)
	defer cancel()
	view := OperationApproval{ID: id, Action: action, RoomID: roomID, PMID: pmID, Consequence: operationCleanup(action),
		Targets: approvalTargets(database, action, target), ExpiresAt: p.expires.UTC().Format(time.RFC3339)}
	pendingApprovals.Lock()
	p.view = view
	pendingApprovals.Unlock()

	select {
	case approved := <-p.ch:
		if !approved || ctx.Err() != nil {
			return "", db.ErrOperationApproval
		}
		if err := database.ApproveOperation(id); err != nil {
			return "", err
		}
		return id, nil
	case <-ctx.Done():
		return "", fmt.Errorf("尚未取得使用者批准，資料未改動；請在工作室的確認卡批准後重試：%w", ctx.Err())
	}
}

func approvalTargets(database *db.DB, action, target string) []ApprovalTarget {
	ids := []string{target}
	if action == "delete_sessions" {
		ids = strings.Split(target, ",")
	}
	out := make([]ApprovalTarget, 0, len(ids))
	for _, id := range ids {
		item := ApprovalTarget{ID: id}
		if s, err := database.GetSession(id); err == nil {
			item.Name = s.Name
		}
		out = append(out, item)
	}
	return out
}

func operationCleanup(action string) string {
	switch action {
	case "room_delete":
		return "刪除成員關係、備忘、派工與本工作室佇列／批次；保留 session 與歷史。"
	case "reset_session":
		return "清除目標的續接、訊息、佇列，取消待處理批次與額度續跑；保留 session 與 provider 本機歷史。"
	default:
		return "刪除目標 session、訊息、佇列、輸入與批次紀錄、成員關係及無共用存取的附件 metadata，撤銷分享；不刪 provider 本機檔案。"
	}
}

func sessionBusyForDelete(sessionID string) error {
	if taskIsActive(sessionID) || shellTaskActive(sessionID) || peekShellPending(sessionID) != nil || questionPending(sessionID) != nil {
		return fmt.Errorf("session 忙碌，未刪除")
	}
	if _, waiting := permPending(sessionID); waiting {
		return fmt.Errorf("session 待授權，未刪除")
	}
	return nil
}

// DeleteSessionApproved 與派工共用鎖，防止閒置檢查後才啟動任務。
func DeleteSessionApproved(database *db.DB, sessionID, roomID, pmID, approval string) error {
	lock := dispatchLock(sessionID)
	lock.Lock()
	defer lock.Unlock()
	if err := sessionBusyForDelete(sessionID); err != nil {
		return err
	}
	return database.DeleteSessionApproved(sessionID, roomID, pmID, approval)
}

// DeleteSessionsApproved 一次批准刪整批：依 id 排序逐一上鎖（避免互鎖），任何一位忙碌就整批不動。
func DeleteSessionsApproved(database *db.DB, ids []string, roomID, pmID, approval string) error {
	key, err := db.SessionBatchKey(ids)
	if err != nil {
		return err
	}
	sorted := strings.Split(key, ",")
	for _, id := range sorted {
		dispatchLock(id).Lock()
	}
	defer func() {
		for i := len(sorted) - 1; i >= 0; i-- {
			dispatchLock(sorted[i]).Unlock()
		}
	}()
	for _, id := range sorted {
		if err := sessionBusyForDelete(id); err != nil {
			return fmt.Errorf("%s：%w", id, err)
		}
	}
	return database.DeleteSessionsApproved(sorted, roomID, pmID, approval)
}

// DB 狀態可能先回 idle、實際程序尚在收尾；鎖內連記憶體任務一起重驗。
func DeleteRoomApproved(database *db.DB, roomID, pmID, approval string) error {
	room, err := database.GetRoom(roomID)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(room.Members))
	for _, member := range room.Members {
		ids = append(ids, member.SessionID)
	}
	sort.Strings(ids)
	for _, id := range ids {
		dispatchLock(id).Lock()
	}
	defer func() {
		for i := len(ids) - 1; i >= 0; i-- {
			dispatchLock(ids[i]).Unlock()
		}
	}()
	for _, id := range ids {
		if id == pmID {
			continue
		}
		if taskIsActive(id) || shellTaskActive(id) || peekShellPending(id) != nil || questionPending(id) != nil {
			return fmt.Errorf("成員忙碌，未刪除工作室")
		}
		if _, waiting := permPending(id); waiting {
			return fmt.Errorf("成員待授權，未刪除工作室")
		}
	}
	if err := database.DeleteRoomAsPM(roomID, pmID, approval); err != nil {
		return err
	}
	if room.Mode == db.RoomModeTasks {
		database.ReleaseAutoTaskManager(pmID, room.Name)
		NotifySessionsChanged()
	}
	return nil
}
