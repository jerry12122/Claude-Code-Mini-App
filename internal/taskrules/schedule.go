// Package taskrules 是任務模式的純規則：排程、畫面狀態、脈絡包與合併回報。
//
// 本套件不讀寫資料庫、不開行程、不讀時鐘，也不依賴其他內部套件。
// 上限、時間與任務快照一律由呼叫端傳入。
package taskrules

import "strings"

// Job 是排程判斷用的一筆任務快照。
// occupying 由呼叫端填入目前佔用名額的任務；waiting 必須已依建立順序排好。
type Job struct {
	ID         string
	AgentType  string
	WorkDir    string
	ParallelOK bool
}

// Limits 的數字由呼叫端傳入。規格預設是全域 3、每種 agent 2，本套件不寫死。
type Limits struct {
	Global   int
	PerAgent int
}

// NextToRun 依 FIFO 挑出此刻可以開始的排隊任務。
// 被資料夾或上限擋住的任務會被跳過，不擋住後面的任務。
// 每挑中一筆就把它算進佔用，後面的候選才看得到剛開跑的名額。
func NextToRun(occupying, waiting []Job, limits Limits) []Job {
	held := append([]Job(nil), occupying...)
	var started []Job
	for _, job := range waiting {
		if !CanStart(job, held, limits) {
			continue
		}
		started = append(started, job)
		held = append(held, job)
	}
	return started
}

// CanStart 判斷單一候選任務現在能不能開始。
func CanStart(candidate Job, occupying []Job, limits Limits) bool {
	if limits.Global <= 0 || limits.PerAgent <= 0 {
		return false
	}
	if len(occupying) >= limits.Global {
		return false
	}
	if countAgent(occupying, candidate.AgentType) >= limits.PerAgent {
		return false
	}
	return !folderBlocked(candidate, occupying)
}

func countAgent(occupying []Job, agentType string) int {
	n := 0
	for _, job := range occupying {
		if job.AgentType == agentType {
			n++
		}
	}
	return n
}

// folderBlocked：同一資料夾預設一次只跑一個。
// 只有候選與該資料夾裡已在跑的任務全部標為可並行時，才允許同時跑。
func folderBlocked(candidate Job, occupying []Job) bool {
	for _, job := range occupying {
		if !sameDir(job.WorkDir, candidate.WorkDir) {
			continue
		}
		if !candidate.ParallelOK || !job.ParallelOK {
			return true
		}
	}
	return false
}

// sameDir 只做字串正規化，不碰檔案系統。
// 反斜線改成斜線、去掉尾端分隔，並忽略大小寫，讓 Windows 路徑寫法不同仍算同一資料夾。
func sameDir(a, b string) bool {
	return normalizeDir(a) == normalizeDir(b)
}

func normalizeDir(path string) string {
	path = strings.TrimSpace(path)
	path = strings.ReplaceAll(path, "\\", "/")
	path = strings.TrimRight(path, "/")
	return strings.ToLower(path)
}
