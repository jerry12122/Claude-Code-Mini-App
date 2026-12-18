package auth

import (
	"testing"
	"time"
)

func TestStoreLockIdleUnlockAndGrace(t *testing.T) {
	s := NewStore(time.Hour)
	now := time.Now()
	s.now = func() time.Time { return now }
	tok, err := s.Create(7)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := s.State(tok)
	if st.Locked {
		t.Fatal("新登入預設不該鎖住")
	}
	now = now.Add(4 * time.Minute)
	if s.LockIfIdle(tok, 5*time.Minute) {
		t.Fatal("未滿閒置時間就鎖了")
	}
	s.Touch(tok)
	now = now.Add(4 * time.Minute)
	if s.LockIfIdle(tok, 5*time.Minute) {
		t.Fatal("操作後應重新起算閒置")
	}
	now = now.Add(2 * time.Minute)
	if !s.LockIfIdle(tok, 5*time.Minute) {
		t.Fatal("閒置超過應上鎖")
	}
	select {
	case <-st.LockCh:
	default:
		t.Fatal("上鎖要通知 WebSocket")
	}
	if s.Touch(tok) {
		t.Fatal("鎖住時操作不該解鎖")
	}
	if s.RecentlyUnlocked(7, time.Minute) {
		t.Fatal("沒解鎖過不該有寬限期")
	}
	if !s.Unlock(tok) {
		t.Fatal("解鎖失敗")
	}
	st, _ = s.State(tok)
	if st.Locked {
		t.Fatal("解鎖後仍鎖住")
	}
	select {
	case <-st.LockCh:
		t.Fatal("解鎖後應換新的通知頻道")
	default:
	}
	if !s.RecentlyUnlocked(7, time.Minute) {
		t.Fatal("剛解鎖應在寬限期內")
	}
	now = now.Add(2 * time.Minute)
	if s.RecentlyUnlocked(7, time.Minute) {
		t.Fatal("寬限期過了")
	}
	s.LockAll()
	if !s.LockIfIdle(tok, 0) {
		t.Fatal("全部鎖定後應鎖住")
	}
}

func TestStoreResetIdleAndLockAllClearsGrace(t *testing.T) {
	s := NewStore(time.Hour)
	now := time.Now()
	s.now = func() time.Time { return now }
	tok, _ := s.Create(9)
	s.Unlock(tok)
	now = now.Add(time.Hour - time.Minute)
	s.ResetIdle()
	if s.LockIfIdle(tok, time.Minute) {
		t.Fatal("ResetIdle 後應從現在起算")
	}
	s.LockAll()
	if s.RecentlyUnlocked(9, time.Hour) {
		t.Fatal("全部鎖定要清掉寬限期")
	}
}
