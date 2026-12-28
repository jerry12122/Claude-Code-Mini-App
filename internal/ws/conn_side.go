package ws

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

// sideTimeout 是側問的上限；測試可縮短。
var sideTimeout = 120 * time.Second

// sidePreamble 放在問題前面：說明這不是新任務，同時避免 /compact 之類的問題被 CLI 當成指令。
const sidePreamble = "這是一個不會寫進對話的側問。只根據目前對話已有的內容簡短回答，" +
	"不要使用工具、不要繼續原本的工作、不要附上回覆選項區塊；對話裡沒有的就說不知道。\n\n問題：\n"

// startSide 處理 side_question：另開一個不落地的子程序回答，結果只送回這條連線。
// 不登記任務、不寫資料庫，所以不影響進行中的回合、佇列與會話狀態。新的側問會取代還沒回答的上一則。
func (h *wsConn) startSide(msg clientMsg) {
	reject := func(code, text string) {
		h.send(serverMsg{Type: "side_answer", RequestID: msg.RequestID, Code: code, Content: text})
	}
	// 條件與外掛相同：只有擁有者的聊天畫面。
	if !h.canRunPlugins() {
		reject("forbidden", "只有擁有者可以側問")
		return
	}
	if !agent.AgentSupportsSide(h.agentType) {
		reject("unsupported", "這個 agent 不支援側問")
		return
	}
	question := strings.TrimSpace(msg.Data)
	if question == "" {
		reject("failed", "請輸入問題")
		return
	}
	opts, cleanup, code, err := h.sideOptions(question)
	if err != nil {
		reject(code, err.Error())
		return
	}
	runner, err := agent.NewRunner(h.agentType)
	if err != nil {
		cleanup()
		reject("failed", err.Error())
		return
	}

	h.cancelSide("")
	ctx, cancel := context.WithTimeout(h.connectionCtx, sideTimeout)
	h.sideID, h.sideCancel = msg.RequestID, cancel
	go func() {
		defer cleanup()
		defer cancel()
		start := time.Now()
		answer, err := runSide(ctx, runner, opts)
		switch {
		case errors.Is(ctx.Err(), context.Canceled): // 使用者關閉、被取代或斷線，畫面已經不等了
			slog.Info("[side] 已取消", "session", h.sessionID)
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			slog.Warn("[side] 逾時", "session", h.sessionID)
			reject("timeout", "側問超過時間上限，已停止")
		case err != nil:
			slog.Warn("[side] 失敗", "session", h.sessionID, "err", err)
			reject("failed", err.Error())
		default:
			slog.Info("[side] 完成", "session", h.sessionID, "question_len", len(question), "answer_len", len(answer), "duration", time.Since(start))
			h.send(serverMsg{Type: "side_answer", RequestID: msg.RequestID, Content: answer})
		}
	}()
}

// cancelSide 停掉進行中的側問；帶 requestID 時只停那一則，免得晚到的取消停掉新的。
// 只在讀取迴圈裡呼叫，所以欄位不用上鎖。
func (h *wsConn) cancelSide(requestID string) {
	if h.sideCancel == nil || (requestID != "" && requestID != h.sideID) {
		return
	}
	h.sideCancel()
	h.sideCancel = nil
}

// sideOptions 組出和一般回合相同的參數（模型、帳號、指令、MCP），prompt cache 才接得上。
func (h *wsConn) sideOptions(question string) (opts agent.RunOptions, cleanup func(), code string, err error) {
	cleanup = func() {}
	s, err := h.database.GetSession(h.sessionID)
	if err != nil {
		return opts, cleanup, "failed", err
	}
	if strings.TrimSpace(s.AgentSessionID) == "" {
		return opts, cleanup, "no_context", errors.New("先開始對話才能側問")
	}
	account, err := ResolveAccount(h.agentType, s.AgentProfile)
	if err != nil {
		return opts, cleanup, "failed", err
	}
	system := nativeSystemInstruction(s)
	if h.replyOptionsEnabled(s) {
		_, system = withReplyOptionsRule(h.agentType, isCodexQuestionsMode(s), s.CliExtraArgs, "", system)
	}
	extra := h.runExtraArgs(s, s.PermissionMode, s.CliExtraArgs, nil, 0, nil)
	if h.isClaude {
		if path, rm, cfgErr := h.ho.writeClaudeMCPConfig(h.sessionID, extra); cfgErr == nil {
			extra[agent.ArgPermPromptConfig] = path
			cleanup = rm
		}
	}
	return agent.RunOptions{
		Prompt:            sidePreamble + question,
		SystemInstruction: system,
		SessionID:         s.AgentSessionID,
		WorkDir:           s.WorkDir,
		ExtraArgs:         extra,
		CliExtraArgs:      s.CliExtraArgs,
		Account:           account,
		Side:              true,
	}, cleanup, "", nil
}

func runSide(ctx context.Context, runner agent.Runner, opts agent.RunOptions) (string, error) {
	var text strings.Builder
	var result string
	var evErr error
	err := runner.Run(ctx, opts, func(e agent.Event) {
		switch e.Type {
		case agent.EventDelta:
			text.WriteString(e.Text)
		case agent.EventDone:
			result = e.ResultText
		case agent.EventError:
			evErr = e.Err
		}
	})
	if evErr != nil {
		return "", evErr
	}
	if err != nil {
		return "", err
	}
	// 有最終結果就用它：累積文字可能夾著工具被擋下之前的半句話。
	answer := strings.TrimSpace(result)
	if answer == "" {
		answer = strings.TrimSpace(text.String())
	}
	if answer == "" {
		return "", errors.New("agent 沒有回答內容")
	}
	return answer, nil
}
