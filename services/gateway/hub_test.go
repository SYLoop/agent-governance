package gateway

import (
	"context"
	"testing"
	"time"
)

func TestHubWakesWaiter(t *testing.T) {
	h := NewHub()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		seen := h.Generation("ep")
		if err := h.Wait(ctx, "ep", seen); err != nil {
			t.Errorf("wait: %v", err)
		}
		close(done)
	}()
	time.Sleep(20 * time.Millisecond)
	h.Notify("ep")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waiter was not woken")
	}
}

func TestHubWaitSeesNotifyThatAlreadyHappened(t *testing.T) {
	h := NewHub()
	seen := h.Generation("ep")
	h.Notify("ep")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := h.Wait(ctx, "ep", seen); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("wait blocked for %s", time.Since(start))
	}
}
