package ws

import (
	"context"
	"fmt"
	"time"
)

// StopAllWork 在伺服器關閉時呼叫：先擋下新工作，再取消所有 agent 與終端機任務，
// 並等所有工作 goroutine 收尾或 ctx 逾時。
//
// 取消任務的 context 會觸發各 runner 的 cmd.Cancel → proc.KillTree，整棵子程序樹一起結束；
// 回合也會照中斷路徑把訊息與會話狀態寫回 DB。不這樣做的話，子程序開在獨立的 process group，
// 伺服器結束後 claude、codex 等 CLI 會留在背景繼續跑、繼續耗用額度。
//
// 結束時把維護狀態還原成呼叫前的樣子：同一個行程內之後再啟動的伺服器（例如測試）才不會被擋住，
// 桌面更新已取得的維護權也不會被這裡放掉。
func StopAllWork(ctx context.Context) error {
	gate.mu.Lock()
	wasMaint := gate.maint
	gate.maint = true
	gate.mu.Unlock()
	defer func() {
		if wasMaint {
			return
		}
		gate.mu.Lock()
		gate.maint = false
		gate.mu.Unlock()
	}()

	for _, id := range runningSessionIDs() {
		taskCancel(id)
	}
	for _, id := range runningShellSessionIDs() {
		shellTaskCancel(id)
	}

	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		gate.mu.Lock()
		n := gate.inflight
		gate.mu.Unlock()
		if n == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("ws: 關閉時仍有 %d 個工作未收尾: %w", n, ctx.Err())
		case <-tick.C:
		}
	}
}

// runningSessionIDs 取出目前有 agent 任務的會話；取消必須在解鎖後做，因為取消回呼可能重取任務鎖。
func runningSessionIDs() []string {
	taskManager.mu.Lock()
	defer taskManager.mu.Unlock()
	ids := make([]string, 0, len(taskManager.tasks))
	for id := range taskManager.tasks {
		ids = append(ids, id)
	}
	return ids
}

// runningShellSessionIDs 取出目前有終端機指令在跑的會話。
func runningShellSessionIDs() []string {
	shellTaskManager.mu.Lock()
	defer shellTaskManager.mu.Unlock()
	ids := make([]string, 0, len(shellTaskManager.tasks))
	for id := range shellTaskManager.tasks {
		ids = append(ids, id)
	}
	return ids
}
