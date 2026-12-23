package codex

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func ackCodexSteer(req agent.SteerRequest, err error) {
	if req.Ack == nil {
		return
	}
	select {
	case req.Ack <- err:
	default:
	}
}

func closeCodexSteer(opts agent.RunOptions) {
	if opts.OnSteerClosed != nil {
		opts.OnSteerClosed()
	}
}

func onceCloseCodexSteer(opts agent.RunOptions) func() {
	var once sync.Once
	return func() { once.Do(func() { closeCodexSteer(opts) }) }
}

// startCodexSteerPump 在回合進行中把插話轉成 turn/steer。結束時關閉插話入口。
func startCodexSteerPump(ctx context.Context, client *appServerClient, threadID, turnID string, opts agent.RunOptions, closeSteer func()) func() {
	if closeSteer == nil {
		closeSteer = onceCloseCodexSteer(opts)
	}
	if opts.Steer == nil {
		return closeSteer
	}
	pumpCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		pumpCodexSteer(pumpCtx, client, threadID, turnID, opts.Steer)
	}()
	return func() {
		cancel()
		closeSteer()
		<-done
	}
}

func pumpCodexSteer(ctx context.Context, client *appServerClient, threadID, turnID string, steer <-chan agent.SteerRequest) {
	for {
		select {
		case <-ctx.Done():
			return
		case req, ok := <-steer:
			if !ok {
				return
			}
			ackCodexSteer(req, sendCodexSteer(ctx, client, threadID, turnID, req.Text))
		}
	}
}

func sendCodexSteer(ctx context.Context, client *appServerClient, threadID, turnID, text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("插話是空的")
	}
	if threadID == "" || turnID == "" {
		return fmt.Errorf("目前沒有可插話的 Codex 回合")
	}
	var res turnSteerResult
	err := client.call(ctx, appServerMethodTurnSteer, turnSteerParams{
		ThreadID: threadID,
		Input: []turnInputTextItem{
			{Type: "text", Text: text, TextElements: []any{}},
		},
		ExpectedTurnID: turnID,
	}, &res)
	if err != nil {
		return err
	}
	if res.TurnID != "" && res.TurnID != turnID {
		return fmt.Errorf("codex app-server turn/steer 回到不同回合")
	}
	return nil
}
