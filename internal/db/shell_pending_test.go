package db

import (
	"sync"
	"testing"
)

func TestTakeShellPending_FirstWins(t *testing.T) {
	database, err := Open(t.TempDir() + "/shell-pending.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	s, err := database.CreateSession("shell", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}

	pending := `{"line":"echo once","cmd":"echo"}`
	if err := database.UpdateShellPending(s.ID, pending); err != nil {
		t.Fatal(err)
	}

	first, err := database.TakeShellPending(s.ID, pending)
	if err != nil || !first {
		t.Fatalf("first=%v err=%v", first, err)
	}
	second, err := database.TakeShellPending(s.ID, pending)
	if err != nil || second {
		t.Fatalf("第二次取出不應成功 second=%v err=%v", second, err)
	}
	got, err := database.GetSession(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ShellPending != "" {
		t.Fatalf("取出後 shell_pending 應為空，實際 %q", got.ShellPending)
	}

	if taken, err := database.TakeShellPending(s.ID, ""); err != nil || taken {
		t.Fatalf("空 expected 不應取出 taken=%v err=%v", taken, err)
	}
	if err := database.UpdateShellPending(s.ID, pending); err != nil {
		t.Fatal(err)
	}
	mismatch, err := database.TakeShellPending(s.ID, `{"line":"other"}`)
	if err != nil || mismatch {
		t.Fatalf("內容不符不應取出 mismatch=%v err=%v", mismatch, err)
	}
}

func TestTakeShellPending_ConcurrentFirstWins(t *testing.T) {
	database, err := Open(t.TempDir() + "/shell-pending-race.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	s, err := database.CreateSession("shell-race", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	pending := `{"line":"echo race","cmd":"echo"}`
	if err := database.UpdateShellPending(s.ID, pending); err != nil {
		t.Fatal(err)
	}

	const n = 8
	var wg sync.WaitGroup
	wins := make(chan bool, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			taken, err := database.TakeShellPending(s.ID, pending)
			if err != nil {
				t.Errorf("TakeShellPending: %v", err)
				wins <- false
				return
			}
			wins <- taken
		}()
	}
	wg.Wait()
	close(wins)
	got := 0
	for taken := range wins {
		if taken {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("同時取出應只有一次成功，實際 %d", got)
	}
}
