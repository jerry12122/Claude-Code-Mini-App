package shell

import "testing"

func TestTokenMatchesAllowlist_FirstToken(t *testing.T) {
	list := []string{"git", "ls"}
	if !tokenMatchesAllowlist("git status", list) {
		t.Fatal("git should match")
	}
	if !tokenMatchesAllowlist("GIT status", list) {
		t.Fatal("case insensitive")
	}
	if !tokenMatchesAllowlist("ls -la", list) {
		t.Fatal("ls should match")
	}
	if tokenMatchesAllowlist("rm -f", list) {
		t.Fatal("rm should not match")
	}
}

// 清單外的指令不會被拒絕，而是轉為待確認；串接字元則一律拒絕。
func TestClassifyShellLine_OutsideListNeedsConfirm(t *testing.T) {
	list := []string{"git"}
	if run, confirm, err := ClassifyShellLine("rm -f x", list); err != nil || run || !confirm {
		t.Fatalf("清單外指令應待確認，得到 run=%v confirm=%v err=%v", run, confirm, err)
	}
	for _, line := range []string{"git status && rm -rf /", "git status | xargs rm"} {
		if _, _, err := ClassifyShellLine(line, list); err == nil {
			t.Fatalf("%q 應被拒絕", line)
		}
	}
}

func TestEffectiveAllowlist_Dedupe(t *testing.T) {
	got := EffectiveAllowlist([]string{"git", "GIT"}, []string{"git", "ls"})
	if len(got) != 2 {
		t.Fatalf("want 2 unique, got %v", got)
	}
}

func TestClassifyShellLine(t *testing.T) {
	run, need, err := ClassifyShellLine("git status", []string{"git"})
	if err != nil || !run || need {
		t.Fatalf("git in list: run=%v need=%v err=%v", run, need, err)
	}
	run, need, err = ClassifyShellLine("docker ps", []string{"git"})
	if err != nil || run || !need {
		t.Fatalf("docker not in list: run=%v need=%v err=%v", run, need, err)
	}
	run, need, err = ClassifyShellLine("docker ps", nil)
	if err != nil || run || !need {
		t.Fatalf("empty effective should require confirm: run=%v need=%v err=%v", run, need, err)
	}
	_, _, err = ClassifyShellLine("git status && rm -rf /", nil)
	if err == nil {
		t.Fatal("chaining should error even when effective empty")
	}
}
