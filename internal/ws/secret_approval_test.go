package ws

import (
	"testing"
	"time"
)

func cmdSpec() CommandSpec {
	return CommandSpec{SecretID: "tok", Executable: "python", Args: []string{"-c", "print(1)"}, Injection: "env:TOKEN", WorkDir: "/w"}
}

func TestApprovalApproveOnceThenNeedsNew(t *testing.T) {
	notes := freshSecrets(t)
	res := RequestCommandApproval("S1", cmdSpec(), "")
	if res.Status != "approval_pending" || res.ApprovalID == "" {
		t.Fatalf("res=%+v", res)
	}
	cards := notes.ofType("command_approval")
	if len(cards) != 1 {
		t.Fatalf("應顯示一張核准卡: %d", len(cards))
	}
	a := cards[0].Approval
	if a.ApprovalID != res.ApprovalID || a.Executable != "python" || len(a.Args) != 2 || a.Args[1] != "print(1)" ||
		a.Injection != "env:TOKEN" || a.WorkDir != "/w" || a.SecretID != "tok" || a.ExpiresAt == 0 {
		t.Fatalf("卡片應顯示完整指令: %+v", a)
	}
	// 尚未決定時輪詢仍是 pending 且不重複建卡。
	if again := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID); again.Status != "approval_pending" || again.ApprovalID != res.ApprovalID {
		t.Fatalf("again=%+v", again)
	}
	if len(notes.ofType("command_approval")) != 1 {
		t.Fatal("輪詢不應重複建卡")
	}

	if err := DecideCommandApproval("S1", res.ApprovalID, true, false); err != nil {
		t.Fatal(err)
	}
	if done := notes.ofType("command_approval_done"); len(done) != 1 || done[0].Approval.Status != "approved" {
		t.Fatalf("done=%+v", done)
	}
	if run := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID); run.Status != "approved" {
		t.Fatalf("核准後帶 approval_id 應放行: %+v", run)
	}
	next := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID)
	if next.Status != "approval_pending" || next.ApprovalID == res.ApprovalID {
		t.Fatalf("用盡後需新核准: %+v", next)
	}
}

func TestApprovalChangedArgsNeedNewApproval(t *testing.T) {
	freshSecrets(t)
	res := RequestCommandApproval("S1", cmdSpec(), "")
	_ = DecideCommandApproval("S1", res.ApprovalID, true, false)
	changed := cmdSpec()
	changed.Args = []string{"-c", "print(2)"}
	got := RequestCommandApproval("S1", changed, res.ApprovalID)
	if got.Status != "approval_pending" || got.ApprovalID == res.ApprovalID {
		t.Fatalf("引數改變不能沿用核准: %+v", got)
	}
	// 原本核准的指令仍可執行一次，不受影響。
	if run := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID); run.Status != "approved" {
		t.Fatalf("原指令應仍可放行: %+v", run)
	}
}

// 「之後不再問」：同用途直接放行、同用途等待中的卡一起定案；別的 session 與別的用途不受影響。
func TestApprovalRememberScope(t *testing.T) {
	freshSecrets(t)
	if err := secrets.vault.Put("tok", "", []byte("v"), 300, 0); err != nil {
		t.Fatal(err)
	}
	spec := func(code, scope string) CommandSpec {
		c := cmdSpec()
		c.Args, c.Scope, c.ScopeLabel = []string{"-c", code}, scope, "說明"
		return c
	}
	a, b := RequestCommandApproval("S1", spec("1", "any"), ""), RequestCommandApproval("S1", spec("2", "any"), "")
	other := RequestCommandApproval("S1", spec("1", "other"), "")
	if err := DecideCommandApproval("S1", a.ApprovalID, true, true); err != nil {
		t.Fatal(err)
	}
	if got := PendingCommandApprovals("S1"); len(got) != 1 || got[0].ApprovalID != other.ApprovalID {
		t.Fatalf("同用途等待中的卡應一起定案，其他用途要留著: %+v", got)
	}
	if approvalAwaitingAgent("S1", b.ApprovalID, "approved")() != true {
		t.Fatal("一起定案的卡應是 approved")
	}
	for _, code := range []string{"1", "2", "3"} {
		if got := RequestCommandApproval("S1", spec(code, "any"), ""); got.Status != "approved" {
			t.Fatalf("同用途 %s 應直接放行: %+v", code, got)
		}
	}
	if got := RequestCommandApproval("S1", spec("1", "any"), a.ApprovalID); got.Status != "approved" || approvalAwaitingAgent("S1", a.ApprovalID, "approved")() {
		t.Fatal("agent 用掉核准後不該再被喚醒")
	}
	if got := RequestCommandApproval("S2", spec("1", "any"), ""); got.Status != "approval_pending" {
		t.Fatalf("別的 session 要另外核准: %+v", got)
	}
	secrets.vault.Revoke("tok")
	if got := RequestCommandApproval("S1", spec("9", "any"), ""); got.Status != "approval_pending" {
		t.Fatalf("密文撤銷後核准要失效: %+v", got)
	}

	// 沒有提供記住選項的卡，即使訊息帶 remember 也只核准一次。
	c := RequestCommandApproval("S1", spec("1", ""), "")
	if err := DecideCommandApproval("S1", c.ApprovalID, true, true); err != nil {
		t.Fatal(err)
	}
	if got := RequestCommandApproval("S1", spec("1", ""), ""); got.Status == "approved" {
		t.Fatal("用途為空時不能記住")
	}
}

func TestApprovalDenyAndTimeoutBothDenied(t *testing.T) {
	notes := freshSecrets(t)
	res := RequestCommandApproval("S1", cmdSpec(), "")
	_ = DecideCommandApproval("S1", res.ApprovalID, false, false)
	if got := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID); got.Status != "denied" {
		t.Fatalf("拒絕應回 denied: %+v", got)
	}

	old := approvalTimeout
	approvalTimeout = 40 * time.Millisecond
	t.Cleanup(func() { approvalTimeout = old })
	res = RequestCommandApproval("S1", cmdSpec(), "")
	time.Sleep(150 * time.Millisecond)
	if got := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID); got.Status != "denied" {
		t.Fatalf("逾時視為拒絕: %+v", got)
	}
	if err := DecideCommandApproval("S1", res.ApprovalID, true, false); err == nil {
		t.Fatal("逾時後不能再核准")
	}
	done := notes.ofType("command_approval_done")
	if len(done) != 2 || done[1].Approval.Status != "denied" {
		t.Fatalf("done=%+v", done)
	}
}

func TestApprovalDedupesPendingAndRejectsForeignDecision(t *testing.T) {
	freshSecrets(t)
	a := RequestCommandApproval("S1", cmdSpec(), "")
	b := RequestCommandApproval("S1", cmdSpec(), "")
	if a.ApprovalID != b.ApprovalID {
		t.Fatalf("相同指令的待核准請求應合併: %s vs %s", a.ApprovalID, b.ApprovalID)
	}
	if err := DecideCommandApproval("OTHER", a.ApprovalID, true, false); err == nil {
		t.Fatal("非所屬 session 不能決定")
	}
	if err := DecideCommandApproval("S1", "nope", true, false); err == nil {
		t.Fatal("未知核准應被拒絕")
	}
	if got := PendingCommandApprovals("S1"); len(got) != 1 || got[0].ApprovalID != a.ApprovalID {
		t.Fatalf("got=%+v", got)
	}
	if len(PendingCommandApprovals("S2")) != 0 {
		t.Fatal("其他 session 不應列出")
	}
}

func TestApprovalUnusedApprovalExpires(t *testing.T) {
	freshSecrets(t)
	old := approvalKeep
	approvalKeep = 40 * time.Millisecond
	t.Cleanup(func() { approvalKeep = old })
	res := RequestCommandApproval("S1", cmdSpec(), "")
	_ = DecideCommandApproval("S1", res.ApprovalID, true, false)
	time.Sleep(150 * time.Millisecond)
	if got := RequestCommandApproval("S1", cmdSpec(), res.ApprovalID); got.Status != "approval_pending" || got.ApprovalID == res.ApprovalID {
		t.Fatalf("保留期過後應要求新核准: %+v", got)
	}
}
