package agent

// SideAsker 由能回答側問的 runner 實作：依既有對話回答一次，不留下紀錄，也不能動用工具。
// 只有 SupportsSide 為 true 的 runner 才能收到 RunOptions.Side；其他 runner 會忽略這個旗標，直接在主對話執行。
type SideAsker interface {
	SupportsSide() bool
}

// AgentSupportsSide 依已註冊的 runner 判斷這個 agent 類型能不能側問。
func AgentSupportsSide(agentType string) bool {
	r, err := NewRunner(agentType)
	if err != nil {
		return false
	}
	s, ok := r.(SideAsker)
	return ok && s.SupportsSide()
}
