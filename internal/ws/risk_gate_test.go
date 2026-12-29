package ws

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jerry12122/Claude-Code-Mini-App/internal/agent"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/cmdguard"
	"github.com/jerry12122/Claude-Code-Mini-App/internal/db"
)

func bashInput(cmd string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": cmd, "description": "整理"})
	return b
}

// 規則看得懂的不送審查；審查說安全就放行；其餘問使用者，並帶著說明。
func TestRiskGate_threeStages(t *testing.T) {
	var reviewed []cmdguard.Subject
	verdict := cmdguard.Verdict{}
	gate := func(mode string, on bool) *riskGate {
		reviewed = nil
		return &riskGate{mode: mode, on: func() bool { return on }, env: cmdguard.Env{WorkDir: t.TempDir()},
			context: func() string { return "使用者：清掉舊檔" },
			review: func(_ context.Context, s cmdguard.Subject) cmdguard.Verdict {
				reviewed = append(reviewed, s)
				return verdict
			}}
	}
	ctx := context.Background()

	g := gate("bypassPermissions", true)
	if r := g.check(ctx, "Bash", bashInput("curl -s http://127.0.0.1:8080/health")); !r.allow || r.note == "" || len(reviewed) != 0 {
		t.Fatalf("連本機應由規則放行: %+v 審查 %d 次", r, len(reviewed))
	}
	verdict = cmdguard.Verdict{Allow: true, Summary: "刪舊的測試輸出"}
	if r := g.check(ctx, "Bash", bashInput("rm -rf ~")); !r.allow || !strings.Contains(r.note, "刪舊的測試輸出") {
		t.Fatalf("審查放行應執行: %+v", r)
	}
	if s := reviewed[0]; s.Kind != "delete" || s.Request != "使用者：清掉舊檔" || s.Purpose != "整理" || len(s.Facts) == 0 {
		t.Fatalf("送審內容不完整: %+v", s)
	}
	verdict = cmdguard.Verdict{Summary: "刪掉照片", Reason: "找不回來"}
	if r := g.check(ctx, "Bash", bashInput("rm -rf ~")); r.allow || r.review == nil || r.review.Summary != "刪掉照片" || r.review.Reason != "找不回來" {
		t.Fatalf("審查擋下應帶說明問使用者: %+v", r)
	}
	// 使用者自己設定的其他 ask 規則：略過權限時送審查。
	if g.check(ctx, "Bash", bashInput("git push origin main")); len(reviewed) != 3 || reviewed[2].Kind != "" {
		t.Fatalf("其他 ask 規則也要審查: %+v", reviewed)
	}
	// 自動審查模式：不是刪除或連線的，多半是 Claude 自己的審查擋下的，直接問使用者。
	g = gate("auto", true)
	verdict = cmdguard.Verdict{Allow: true, Summary: "x"}
	if r := g.check(ctx, "Bash", bashInput("git push origin main")); r.allow || r.review == nil || r.review.Summary != "x" {
		t.Fatalf("不能蓋過 Claude 自己的審查，但要有說明: %+v", r)
	}
	// 其他模式由使用者決定：不放行，只附上白話說明；改檔案的卡片本來就看得到內容，不必審查。
	for _, mode := range []string{"default", "acceptEdits"} {
		g := gate(mode, true)
		if r := g.check(ctx, "Bash", bashInput("curl -s http://127.0.0.1/")); r.allow || r.review == nil || r.review.Summary != "x" {
			t.Fatalf("%s 應問使用者並附說明: %+v", mode, r)
		}
		if r := g.check(ctx, "Write", json.RawMessage(`{"file_path":"a"}`)); r.allow || r.review != nil || len(reviewed) != 1 {
			t.Fatalf("%s 改檔案不審查: %+v", mode, r)
		}
	}
	g = gate("bypassPermissions", false)
	if r := g.check(ctx, "Bash", bashInput("curl -s http://127.0.0.1/")); r.allow || r.review != nil || len(reviewed) != 0 {
		t.Fatalf("關閉時維持每次都問: %+v", r)
	}
}

// 審查失敗、逾時、答非所問，都要回到問使用者。
func TestReviewRisk_failsClosed(t *testing.T) {
	prev := runReview
	defer func() { runReview = prev }()
	for name, out := range map[string]string{"空白": "", "不是 JSON": "可以", "不認得的結論": `{"verdict":"yes","summary":"x"}`, "沒有說明": `{"verdict":"allow"}`} {
		runReview = func(context.Context, *agent.Account, string, string) (string, error) { return out, nil }
		if v := ReviewRisk(context.Background(), nil, cmdguard.Subject{Content: "rm x"}); v.Allow || v.Reason == "" {
			t.Errorf("%s: %+v", name, v)
		}
	}
	runReview = func(context.Context, *agent.Account, string, string) (string, error) {
		return "", errors.New("額度用完")
	}
	if v := ReviewRisk(context.Background(), nil, cmdguard.Subject{}); v.Allow || v.Reason == "" {
		t.Errorf("失敗應問使用者: %+v", v)
	}
	runReview = func(_ context.Context, _ *agent.Account, system, data string) (string, error) {
		if strings.Contains(system, "\n") || !strings.Contains(data, "要執行的內容") {
			t.Errorf("送出的格式不對: %q", data)
		}
		return "```json\n{\"verdict\":\"allow\",\"summary\":\"查版本\",\"reason\":\"只是讀\"}\n```", nil
	}
	if v := ReviewRisk(context.Background(), nil, cmdguard.Subject{Content: "curl --version"}); !v.Allow || v.Summary != "查版本" {
		t.Errorf("正常放行: %+v", v)
	}
}

// 選了「這一輪不再問」之後，同資料夾的刪除不再問，別的資料夾照問。
func TestClaudeAsker_turnAllowance(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keep", "old")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 測試資料夾在暫存區裡會被規則放行，所以借用不存在於暫存區的路徑形狀。
	home, _ := os.UserHomeDir()
	base := filepath.ToSlash(filepath.Join(home, "zz-miniapp-test-"+t.Name()))
	for _, n := range []string{"a", "b"} {
		if err := os.MkdirAll(filepath.Join(filepath.FromSlash(base), n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	defer os.RemoveAll(filepath.FromSlash(base))

	g := &riskGate{mode: "bypassPermissions", on: func() bool { return true }, env: cmdguard.Env{WorkDir: dir}, context: func() string { return "" },
		review: func(context.Context, cmdguard.Subject) cmdguard.Verdict {
			return cmdguard.Verdict{Summary: "刪", Reason: "不確定"}
		}}
	asks, sid := 0, "s-turn"
	_, unreg := registerClaudeAsker(sid, context.Background(), func(_ context.Context, tools any) bool {
		asks++
		pe := newPendingPerm(tools)
		permSet(sid, pe)
		defer permClear(sid, pe)
		if !permAllowTurn(sid) {
			t.Error("應找得到等待中的請求")
		}
		return <-pe.ch
	}, nil, g, nil)
	defer unreg()
	ask := func(cmd string) bool {
		ok, _ := AskClaudePermission(context.Background(), sid, "Bash", bashInput(cmd), "u-"+cmd)
		return ok
	}
	if !ask("rm -rf "+base+"/a") || asks != 1 {
		t.Fatalf("第一次要問: asks=%d", asks)
	}
	if !ask("rm -rf "+base+"/b") || asks != 1 {
		t.Fatalf("同資料夾這一輪不該再問: asks=%d", asks)
	}
	if ask("rm -rf " + base); asks != 2 {
		t.Fatalf("刪掉整個資料夾不在同意範圍: asks=%d", asks)
	}
}

// 核准好幾張卡之後，審查仍要看得到使用者一開始的要求，而且看不到系統通知裡的「使用者已核准」。
func TestPickReviewContext(t *testing.T) {
	msgs := []*db.Message{{Role: "user", Content: "更早的閒聊"}, {Role: "claude", Content: "舊回報"},
		{Role: "user", Content: "幫我檢查測試機"}, {Role: "claude", Content: "好"}}
	for range 6 {
		msgs = append(msgs, &db.Message{Role: "user", Content: "[系統通知] 使用者已核准指令"}, &db.Message{Role: "claude", Content: "回報"})
	}
	msgs = append(msgs, &db.Message{Role: "user", Author: "別的 AI", Content: "轉述"})
	var got []string
	for _, m := range pickReviewContext(msgs) {
		got = append(got, m.Content)
	}
	if want := "更早的閒聊,幫我檢查測試機,回報,回報,回報,轉述"; strings.Join(got, ",") != want {
		t.Fatalf("got %v", got)
	}
}
