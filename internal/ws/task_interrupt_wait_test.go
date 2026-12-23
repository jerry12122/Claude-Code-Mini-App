package ws

import (
	"context"
	"testing"
	"time"
)

func TestInterruptTaskSessionAndWaitBlocksUntilDone(t *testing.T) {
	sid := "wait-session"
	release := HoldTaskTurn(sid)
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		close(started)
		finished <- InterruptTaskSessionAndWait(context.Background(), nil, sid)
	}()
	<-started
	time.Sleep(80 * time.Millisecond)
	select {
	case err := <-finished:
		t.Fatalf("收尾前不該返回：%v", err)
	default:
	}
	release()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("收尾後應返回")
	}
}

func TestInterruptTaskSessionAndWaitIdleReturnsImmediately(t *testing.T) {
	if err := InterruptTaskSessionAndWait(context.Background(), nil, "idle-session"); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptTaskSessionAndWaitAfterPriorInterrupt(t *testing.T) {
	sid := "wait-after-stop"
	release := HoldTaskTurn(sid)
	InterruptTaskSession(nil, sid)
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		close(started)
		finished <- InterruptTaskSessionAndWait(context.Background(), nil, sid)
	}()
	<-started
	time.Sleep(80 * time.Millisecond)
	select {
	case err := <-finished:
		t.Fatalf("先停止後再等，收尾前不該返回：%v", err)
	default:
	}
	release()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("收尾後應返回")
	}
}

func TestInterruptTaskSessionAndWaitRetryAfterTimeout(t *testing.T) {
	sid := "wait-after-timeout"
	release := HoldTaskTurn(sid)
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := InterruptTaskSessionAndWait(ctx, nil, sid); err == nil {
		t.Fatal("第一次等待應逾時")
	}
	started := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		close(started)
		finished <- InterruptTaskSessionAndWait(context.Background(), nil, sid)
	}()
	<-started
	time.Sleep(80 * time.Millisecond)
	select {
	case err := <-finished:
		t.Fatalf("逾時後再等，收尾前不該返回：%v", err)
	default:
	}
	release()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("收尾後應返回")
	}
}
