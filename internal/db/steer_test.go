package db

import "testing"

func TestAddSteerMessage(t *testing.T) {
	d, err := Open(t.TempDir() + "/steer.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s, err := d.CreateSession("steer", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddUserMessageWithAttachments(s.ID, "先做 A", "", nil); err != nil {
		t.Fatal(err)
	}
	steer, err := d.AddSteerMessage(s.ID, "改做 B", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if steer.Kind != MessageKindSteer {
		t.Fatalf("kind=%q", steer.Kind)
	}
	got, err := d.MessageByID(s.ID, steer.ID)
	if err != nil || got.Kind != MessageKindSteer || got.Content != "改做 B" {
		t.Fatalf("回讀插話: %+v %v", got, err)
	}
}

func TestRecordInputReceiptDuplicate(t *testing.T) {
	d, err := Open(t.TempDir() + "/receipt.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s, err := d.CreateSession("steer", "", t.TempDir(), "default", "claude", nil, "agent")
	if err != nil {
		t.Fatal(err)
	}
	dup, err := d.RecordInputReceipt(s.ID, "owner", "req-1", "改做 B", "", nil)
	if err != nil || dup {
		t.Fatalf("第一次 receipt dup=%v err=%v", dup, err)
	}
	dup, err = d.RecordInputReceipt(s.ID, "owner", "req-1", "改做 B", "", nil)
	if err != nil || !dup {
		t.Fatalf("重送應視為重複 dup=%v err=%v", dup, err)
	}
}
