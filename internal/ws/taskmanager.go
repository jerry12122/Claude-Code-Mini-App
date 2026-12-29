package ws

import (
	"context"
	"crypto/rand"
	"log/slog"
	"sync"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

type taskEntry struct {
	cancel    context.CancelFunc
	done      chan struct{}
	msgID     int64
	startedAt int64 // Unix 毫秒；記錄任務啟動，與瀏覽器連線無關。
	pid       int   // 子進程 PID，Run() 啟動後由 taskSetPid 補上
	softSent  bool  // 是否已送過優雅停止信號（第一次按停止）
}

var taskManager struct {
	mu        sync.Mutex
	tasks     map[string]*taskEntry
	finishing map[string]chan struct{} // 已取消、尚未 close(done) 的回合
}

var interjectedTasks sync.Map // msgID → struct{}；收尾以 LoadAndDelete 一次消耗。

func init() {
	taskManager.tasks = make(map[string]*taskEntry)
	taskManager.finishing = make(map[string]chan struct{})
	pendingPerms.m = make(map[string]*pendingPermEntry)
}

// dispatchLocks 序列化「判斷忙碌→排隊或啟動」與「佇列取出→啟動」。
// runAgent 在 taskCancel 與 taskStart 之間有 DB I/O 空窗；不加鎖時新 input 可能在空窗判定成閒置而插隊。
// 以 session 為 key（同一 session 可能有多條 WS 連線，各自持有 closure）。
// ponytail: 刪除 session 後 mutex 不回收；每個 session 一個，量小可忽略，真的累積再於 DeleteSession 時清掉。
var dispatchLocks sync.Map // sessionID → *sync.Mutex

func dispatchLock(sessionID string) *sync.Mutex {
	m, _ := dispatchLocks.LoadOrStore(sessionID, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// pendingPerms：kiroacp 互動式授權的等待中請求，以 session 為 key。
// 不能放在單一 WS 連線的 closure：發起任務的分頁斷線／重連、別的分頁或 MCP loopback 連線送來的
// allow_once/deny_once 會找不到通道，runner 就永遠卡在等授權。
type pendingPermEntry struct {
	ch    chan bool // true=allow, false=deny；容量 1，只送一次
	tools any       // 重連時重送 permission_request 用

	// 以下由 pendingPerms.mu 保護；outcome 在關閉 done 之前寫好，之後不再變。
	id      string // 這一次請求的隨機識別碼，Telegram 按鈕用它認出是哪一次
	decided bool   // 已有決定或已取消，之後的回答一律無效
	tgUser  int64  // 收到按鈕通知的使用者；0 代表沒有送按鈕
	tgAllow bool   // 那則通知有沒有「允許」
	done    chan struct{}
	outcome string
}

func newPendingPerm(tools any) *pendingPermEntry {
	return &pendingPermEntry{ch: make(chan bool, 1), tools: tools, id: rand.Text(), done: make(chan struct{})}
}

// decide 先到先贏；回傳這次的決定有沒有生效。呼叫端須持有 pendingPerms.mu。
func (e *pendingPermEntry) decide(allow bool) bool {
	if e.decided {
		return false
	}
	e.decided = true
	e.ch <- allow
	return true
}

var pendingPerms struct {
	mu sync.Mutex
	m  map[string]*pendingPermEntry
}

func permSet(sessionID string, e *pendingPermEntry) {
	pendingPerms.mu.Lock()
	pendingPerms.m[sessionID] = e
	pendingPerms.mu.Unlock()
}

// permClear 只刪自己登記的那筆，避免舊請求收尾時刪掉新請求。
func permClear(sessionID string, e *pendingPermEntry) {
	pendingPerms.mu.Lock()
	if pendingPerms.m[sessionID] == e {
		delete(pendingPerms.m, sessionID)
	}
	pendingPerms.mu.Unlock()
}

func permPending(sessionID string) (tools any, ok bool) {
	pendingPerms.mu.Lock()
	defer pendingPerms.mu.Unlock()
	e, ok := pendingPerms.m[sessionID]
	if !ok {
		return nil, false
	}
	return e.tools, true
}

// permResolve 把決定交給等待中的 runner；回傳 false 表示沒有等待中的請求。
func permResolve(sessionID string, allow bool) bool {
	pendingPerms.mu.Lock()
	defer pendingPerms.mu.Unlock()
	e, ok := pendingPerms.m[sessionID]
	if !ok {
		return false
	}
	e.decide(allow) // 已有決定在途（重複點擊）就忽略
	return true
}

// permAllowTurn 允許這一次，並標記使用者選了「這一輪刪這個資料夾裡的東西不再問」。
func permAllowTurn(sessionID string) bool {
	pendingPerms.mu.Lock()
	defer pendingPerms.mu.Unlock()
	e, ok := pendingPerms.m[sessionID]
	if !ok {
		return false
	}
	if ds, isDenial := e.tools.([]agent.PermissionDenial); isDenial && !e.decided {
		for _, d := range ds {
			if d.Review != nil && len(d.Review.TurnDirs) > 0 {
				d.Review.Turn = true
			}
		}
	}
	e.decide(true)
	return true
}

// permFinish 結束一次請求：之後的回答無效，並公布結果給 Telegram 訊息。
func permFinish(sessionID string, e *pendingPermEntry, outcome string) {
	permClear(sessionID, e)
	pendingPerms.mu.Lock()
	e.decided = true
	e.outcome = outcome
	pendingPerms.mu.Unlock()
	close(e.done)
}

// permOfferTelegram 記下按鈕通知送給誰、有沒有給「允許」。要在送出訊息之前呼叫。
func permOfferTelegram(e *pendingPermEntry, userID int64, allow bool) {
	pendingPerms.mu.Lock()
	e.tgUser, e.tgAllow = userID, allow
	pendingPerms.mu.Unlock()
}

type permAnswer int

const (
	permAnswerExpired permAnswer = iota
	permAnswerOK
	permAnswerForbidden
	permAnswerNeedsApp
)

// permAnswerByID 只回答識別碼相符的那一次請求，比對與決定在同一把鎖內完成。
func permAnswerByID(id string, userID int64, allow, lockAllows bool) permAnswer {
	pendingPerms.mu.Lock()
	defer pendingPerms.mu.Unlock()
	for _, e := range pendingPerms.m {
		if e.id == "" || e.id != id {
			continue
		}
		if e.tgUser == 0 || e.tgUser != userID {
			return permAnswerForbidden
		}
		// callback 資料由用戶端送來，沒給過「允許」的訊息也可能送來允許。
		if allow && !(e.tgAllow && lockAllows) {
			return permAnswerNeedsApp
		}
		if e.decide(allow) {
			return permAnswerOK
		}
		return permAnswerExpired
	}
	return permAnswerExpired
}

// taskStartWithDone 在同一次登記內保留通知，避免中斷先移除 entry 後取不到舊通道。
func taskStartWithDone(sessionID string, cancel context.CancelFunc, msgID int64) chan struct{} {
	taskManager.mu.Lock()
	if old, ok := taskManager.tasks[sessionID]; ok && old.cancel != nil {
		old.cancel()
	}
	done := make(chan struct{})
	taskManager.tasks[sessionID] = &taskEntry{cancel: cancel, done: done, msgID: msgID, startedAt: time.Now().UnixMilli()}
	taskManager.mu.Unlock()
	return done
}

func (msg serverMsg) withTaskTiming(sessionID string) serverMsg {
	switch msg.Value {
	case StateThinking, StateStreaming, StateAwaitingConfirm, StateAwaitingInput:
		taskManager.mu.Lock()
		if task := taskManager.tasks[sessionID]; task != nil {
			msg.RunStartedAt = task.startedAt
			msg.ServerTime = time.Now().UnixMilli()
		}
		taskManager.mu.Unlock()
	}
	return msg
}

// taskSetMsgID 在插話切開回覆列後，把任務登記改到新的 assistant 訊息。
// 僅在目前登記仍是舊 msgID 時才改，避免舊任務污染新任務。
func taskSetMsgID(sessionID string, oldID, newID int64) {
	taskManager.mu.Lock()
	if e, ok := taskManager.tasks[sessionID]; ok && e.msgID == oldID {
		e.msgID = newID
	}
	taskManager.mu.Unlock()
}

// taskSetPid 記錄任務對應子進程的 PID，供 taskInterrupt 第一階段送優雅停止信號用。
// 僅在目前登記的任務仍是呼叫者自己（msgID 相同）時才寫入，避免舊任務污染新任務。
func taskSetPid(sessionID string, msgID int64, pid int) {
	taskManager.mu.Lock()
	if e, ok := taskManager.tasks[sessionID]; ok && e.msgID == msgID {
		e.pid = pid
	}
	taskManager.mu.Unlock()
}

// taskEnd 只在目前登記的任務仍是呼叫者自己（msgID 相同）時才刪除，
// 避免舊任務（例如權限被拒後已被 taskCancel 取代）的延遲收尾把新任務的登記誤刪。
func taskEnd(sessionID string, msgID int64) {
	taskManager.mu.Lock()
	if e, ok := taskManager.tasks[sessionID]; ok && e.msgID == msgID {
		delete(taskManager.tasks, sessionID)
	}
	taskManager.mu.Unlock()
}

// taskFinish 與中斷共用鎖，讓最後一次取標記與移除登記不可分割；避免完成後才被補上標記。
func taskFinish(sessionID string, msgID int64) bool {
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	if e := taskManager.tasks[sessionID]; e != nil && e.msgID == msgID {
		delete(taskManager.tasks, sessionID)
	}
	_, interjected := interjectedTasks.LoadAndDelete(msgID)
	return interjected
}

func taskIsActive(sessionID string) bool {
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	_, ok := taskManager.tasks[sessionID]
	return ok
}

// taskCancel 立即強制終止任務（cancel context → cmd.Cancel 觸發 KillTree）。
// 供 reset_context、rerun 等需要立即清乾淨、不留優雅緩衝的路徑使用。
func taskCancel(sessionID string) {
	taskManager.mu.Lock()
	e, ok := taskManager.tasks[sessionID]
	if !ok {
		taskManager.mu.Unlock()
		return
	}
	delete(taskManager.tasks, sessionID)
	rememberFinishingTurnLocked(sessionID, e.done)
	taskManager.mu.Unlock()
	if e != nil && e.cancel != nil {
		e.cancel()
	}
}

// rememberFinishingTurnLocked 在取消後仍保留 done，讓刪除可以等到這一輪真正收尾。
func rememberFinishingTurnLocked(sessionID string, done chan struct{}) {
	if sessionID == "" || done == nil {
		return
	}
	taskManager.finishing[sessionID] = done
	go func() {
		<-done
		taskManager.mu.Lock()
		if taskManager.finishing[sessionID] == done {
			delete(taskManager.finishing, sessionID)
		}
		taskManager.mu.Unlock()
	}()
}

// taskInterruptForRunNow 保留舊回合的完成通知；取消只代表開始收尾，不能代替 done。
func taskInterruptForRunNow(sessionID string) (<-chan struct{}, bool) {
	taskManager.mu.Lock()
	e, ok := taskManager.tasks[sessionID]
	if !ok {
		taskManager.mu.Unlock()
		return nil, false
	}
	done := e.done
	interjectedTasks.Store(e.msgID, struct{}{})
	delete(taskManager.tasks, sessionID)
	rememberFinishingTurnLocked(sessionID, e.done)
	taskManager.mu.Unlock()
	// 取消回呼可能重取任務鎖或登記新任務，須在解鎖及移除舊登記後執行。
	if e.cancel != nil {
		e.cancel()
	}
	return done, true
}

// dropStalePrompts 清掉沒有任務支撐的授權／提問等待項目；有任務在跑時不動，回傳是否真的清了東西。
// 等授權或回答時子進程一定還在等，任務必然已登記；任務已不在、項目卻還在，就是殘留（例如 run 已結束而請求未被取消），
// 留著會讓更新閘門永遠判定忙碌，且 taskCancel 找不到任務、中斷也清不掉。
func dropStalePrompts(sessionID string) bool {
	if taskIsActive(sessionID) {
		return false
	}
	dropped := false
	pendingPerms.mu.Lock()
	if e, ok := pendingPerms.m[sessionID]; ok {
		delete(pendingPerms.m, sessionID)
		e.decide(false) // 若還有人在等就放行為拒絕，避免 goroutine 懸著
		dropped = true
	}
	pendingPerms.mu.Unlock()
	pendingQuestions.Lock()
	if _, ok := pendingQuestions.m[sessionID]; ok {
		delete(pendingQuestions.m, sessionID)
		dropped = true
	}
	pendingQuestions.Unlock()
	if dropped {
		slog.Warn("ws: 清除沒有任務支撐的授權／提問等待項目", "session_id", sessionID)
	}
	return dropped
}

// reapStalePrompts 對所有有等待項目的 session 執行 dropStalePrompts。
func reapStalePrompts() {
	var sids []string
	pendingPerms.mu.Lock()
	for id := range pendingPerms.m {
		sids = append(sids, id)
	}
	pendingPerms.mu.Unlock()
	pendingQuestions.Lock()
	for id := range pendingQuestions.m {
		sids = append(sids, id)
	}
	pendingQuestions.Unlock()
	for _, id := range sids {
		dropStalePrompts(id)
	}
}

// taskInterrupt 按一次「停止」就強制終止（taskCancel → KillTree）。
// 曾改成兩段式（先送 SendInterrupt 優雅信號、第二次按才強制），但優雅信號實務上常被子進程忽略，
// 使用者得連按兩次且第一下無回饋，故退回單段；SendInterrupt／pid／softSent 保留未用，日後要恢復優雅停止可直接接回。
//
// 回傳 true 表示有動作被執行（任務仍在跑），false 表示目前沒有任務可停。
func (h *wsConn) pausePlanTurn() bool {
	taskManager.mu.Lock()
	e := taskManager.tasks[h.sessionID]
	taskManager.mu.Unlock()
	if e == nil {
		return false
	}
	h.pauseQueue()
	if e.cancel != nil {
		e.cancel()
	}
	return true
}

func taskInterrupt(sessionID string) bool {
	if !taskIsActive(sessionID) {
		return false
	}
	taskCancel(sessionID)
	return true
}
