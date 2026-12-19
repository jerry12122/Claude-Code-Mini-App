package auth

import (
	"testing"
	"time"
)

func TestDeleteAllRevokesOnlyThisStore(t *testing.T) {
	web, telegram := NewStore(time.Hour), NewStore(time.Hour)
	a, _ := web.Create(0)
	b, _ := web.Create(1)
	other, _ := telegram.Create(1)
	_, as, _ := web.Lifetime(a)
	_, bs, _ := web.Lifetime(b)
	_, ts, _ := telegram.Lifetime(other)
	web.DeleteAll()
	web.DeleteAll()
	for _, token := range []string{a, b} {
		if valid, _ := web.Validate(token); valid {
			t.Fatal("revoked token survived")
		}
	}
	for _, signal := range []<-chan struct{}{as, bs} {
		select {
		case <-signal:
		default:
			t.Fatal("socket revocation not signalled")
		}
	}
	select {
	case <-ts:
		t.Fatal("other store revoked")
	default:
	}
	if valid, _ := telegram.Validate(other); !valid {
		t.Fatal("other store token lost")
	}
}

func TestValidate_ValidToken(t *testing.T) {
	store := NewStore(time.Hour)
	token, err := store.Create(0)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	valid, tgID := store.Validate(token)
	if !valid {
		t.Fatal("expected valid token")
	}
	if tgID != 0 {
		t.Fatalf("tgID = %d, want 0", tgID)
	}
}

func TestValidate_ExpiredToken(t *testing.T) {
	store := NewStore(time.Millisecond)
	token, err := store.Create(0)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	valid, _ := store.Validate(token)
	if valid {
		t.Fatal("expected expired token to be invalid")
	}
	// 過期後 entry 應已刪除，再次驗證仍無效
	valid, _ = store.Validate(token)
	if valid {
		t.Fatal("expected deleted expired token to remain invalid")
	}
}

func TestValidate_UnknownToken(t *testing.T) {
	store := NewStore(time.Hour)
	valid, _ := store.Validate("unknown-token-abc123")
	if valid {
		t.Fatal("expected unknown token to be invalid")
	}
}

func TestValidate_EmptyToken(t *testing.T) {
	store := NewStore(time.Hour)
	valid, _ := store.Validate("")
	if valid {
		t.Fatal("expected empty token to be invalid")
	}
}

func TestDelete(t *testing.T) {
	store := NewStore(time.Hour)
	token, err := store.Create(42)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	store.Delete(token)
	valid, tgID := store.Validate(token)
	if valid {
		t.Fatal("expected deleted token to be invalid")
	}
	if tgID != 0 {
		t.Fatalf("tgID = %d, want 0", tgID)
	}
}

func TestStoreSetTTLAppliesToNewLogins(t *testing.T) {
	s := NewStore(time.Hour)
	s.SetTTL(72 * time.Hour)
	s.SetTTL(0) // 0 不改
	token, err := s.Create(0)
	if err != nil {
		t.Fatal(err)
	}
	exp, _, ok := s.Lifetime(token)
	if !ok || time.Until(exp) < 71*time.Hour {
		t.Fatalf("新登入應套用 72 小時：%v", time.Until(exp))
	}
}
