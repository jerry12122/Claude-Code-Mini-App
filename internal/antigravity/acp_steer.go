package antigravity

import (
	"errors"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func ackACPSteer(req agent.SteerRequest, err error) {
	if req.Ack == nil {
		return
	}
	select {
	case req.Ack <- err:
	default:
	}
}

func drainPromptOutcomes[T any](done <-chan T, outstanding int) {
	for outstanding > 0 {
		<-done
		outstanding--
	}
}

// rejectSteer：這一輪沒有可寫的 ACP 連線。先關入口，再把後續插話 Ack 成失敗，讓上層改排隊。
func rejectSteer(opts agent.RunOptions, reason string) {
	if opts.OnSteerClosed != nil {
		opts.OnSteerClosed()
	}
	if opts.Steer == nil {
		return
	}
	go func() {
		for req := range opts.Steer {
			ackACPSteer(req, errors.New(reason))
		}
	}()
}
