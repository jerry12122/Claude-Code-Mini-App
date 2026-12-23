package agent

import (
	"context"
	"testing"
)

type plainRunner struct{}

func (plainRunner) Name() string { return "plain" }
func (plainRunner) Run(context.Context, RunOptions, EventCallback) error {
	return nil
}

type steerRunner struct{ plainRunner }

func (steerRunner) SupportsSteer() bool { return true }

func TestSupportsSteer(t *testing.T) {
	t.Parallel()
	if SupportsSteer(nil) {
		t.Fatal("nil runner 不應支援插話")
	}
	if SupportsSteer(plainRunner{}) {
		t.Fatal("未實作 Steerer 的 runner 不應支援插話")
	}
	if !SupportsSteer(steerRunner{}) {
		t.Fatal("實作 Steerer 且回 true 時應支援插話")
	}
	if AgentSupportsSteer("definitely-missing-agent") {
		t.Fatal("未知 agent 不應支援插話")
	}
}
