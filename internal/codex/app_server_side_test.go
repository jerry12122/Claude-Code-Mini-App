package codex

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
)

func runSideScenario(t *testing.T, scenario string) (string, []fakeTraceEntry, error) {
	t.Helper()
	workDir, tracePath := setupFakeCodexBin(t, scenario)
	var events []agent.Event
	err := (&Runner{}).Run(context.Background(), agent.RunOptions{
		Prompt: "codeword?", SessionID: "thr_main", WorkDir: workDir, SystemInstruction: "rule", Side: true,
		ExtraArgs: map[string]string{agent.ArgCodexMode: "questions"},
	}, collectEvents(&events))
	return collectDeltaText(events), readFakeTrace(t, tracePath), err
}

func TestSideForksReadOnlyWithoutTools(t *testing.T) {
	answer, trace, err := runSideScenario(t, "chat_side")
	if err != nil || answer != "chat-ok" {
		t.Fatalf("answer=%q err=%v", answer, err)
	}
	fork, ok := findTraceMethod(trace, "thread/fork")
	if !ok {
		t.Fatal("沒有呼叫 thread/fork")
	}
	var msg struct {
		Params struct {
			ThreadID, Sandbox, ApprovalPolicy, DeveloperInstructions string
			Ephemeral                                                bool
			Config                                                   map[string]any
		}
	}
	if err := json.Unmarshal(fork.Message, &msg); err != nil {
		t.Fatal(err)
	}
	p := msg.Params
	if p.ThreadID != "thr_main" || !p.Ephemeral || p.Sandbox != "read-only" || p.ApprovalPolicy != "never" || p.DeveloperInstructions != "rule" {
		t.Fatalf("fork params=%+v", p)
	}
	for _, f := range sideDisabledFeatures {
		if p.Config["features."+f] != false {
			t.Errorf("%s 沒有關掉", f)
		}
	}
	server, _ := p.Config["mcp_servers"].(map[string]any)["fake-mcp"].(map[string]any)
	if server["enabled"] != false || p.Config["web_search"] != "disabled" {
		t.Fatalf("config=%v", p.Config)
	}
	turn, _ := findTraceMethod(trace, "turn/start")
	var start struct{ Params turnStartParams }
	if err := json.Unmarshal(turn.Message, &start); err != nil {
		t.Fatal(err)
	}
	if start.Params.ThreadID == "thr_main" || start.Params.SandboxPolicy == nil || start.Params.SandboxPolicy.Type != "readOnly" {
		t.Fatalf("turn params=%+v", start.Params)
	}
}

// 無法確認工具已關閉、或沒有真的分叉時，不能開始回合。
func TestSideRefusesUnsafeFork(t *testing.T) {
	for _, scenario := range []string{"chat_side_config_error", "chat_side_same_thread", "chat_side_writable"} {
		t.Run(scenario, func(t *testing.T) {
			_, trace, err := runSideScenario(t, scenario)
			if err == nil {
				t.Fatal("應回錯誤")
			}
			if _, ok := findTraceMethod(trace, "turn/start"); ok {
				t.Fatal("不該開始回合")
			}
		})
	}
}
