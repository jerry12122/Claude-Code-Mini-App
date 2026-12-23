package agent

// Steerer 由能在回合進行中再收使用者訊息的 runner 實作。
// 不實作或 SupportsSteer 為 false 時，上層把忙碌中的新訊息照舊排進佇列。
type Steerer interface {
	SupportsSteer() bool
}

// SupportsSteer 回報這個 runner 能不能插話。
func SupportsSteer(r Runner) bool {
	s, ok := r.(Steerer)
	return ok && s.SupportsSteer()
}

// AgentSupportsSteer 依已註冊的 runner 判斷這個 agent 類型能不能插話。
// 建立 runner 失敗時視為不支援。
func AgentSupportsSteer(agentType string) bool {
	r, err := NewRunner(agentType)
	if err != nil {
		return false
	}
	return SupportsSteer(r)
}
