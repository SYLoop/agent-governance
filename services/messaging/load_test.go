package messaging

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

const (
	loadGroups   = 8
	loadPerGroup = 250
)

type loadResult struct {
	backend   string
	messages  int
	groups    int
	elapsed   time.Duration
	perSecond float64
	ordering  string
	liveAWS   bool
}

func (r loadResult) line() string {
	return fmt.Sprintf("LOAD backend=%s messages=%d groups=%d elapsed=%s throughput_per_s=%.1f ordering=%s live_aws=%t",
		r.backend, r.messages, r.groups, r.elapsed, r.perSecond, r.ordering, r.liveAWS)
}

func TestLoadOrdering(t *testing.T) {
	natsResult := measureNATS(t)
	snsResult := measureSNS(t)
	t.Log(natsResult.line())
	t.Log(snsResult.line())
	if natsResult.ordering != "per-subject-held" || snsResult.ordering != "per-group-held" {
		t.Fatalf("ordering nats=%s sns=%s", natsResult.ordering, snsResult.ordering)
	}
	if natsResult.perSecond <= 0 || snsResult.perSecond <= 0 {
		t.Fatalf("throughput nats=%v sns=%v", natsResult.perSecond, snsResult.perSecond)
	}
}

func measureNATS(t *testing.T) loadResult {
	t.Helper()
	ns := startNATS(t)
	ctx := context.Background()
	bus, err := Open(ctx, Config{Backend: BackendNATS, NATS: NATSConfig{URL: ns.ClientURL(), MaxDeliver: 5}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })
	return measure(t, "nats-jetstream", bus, KindAudit)
}

func measureSNS(t *testing.T) loadResult {
	t.Helper()
	_, cfg := testAWS(5)
	ctx := context.Background()
	bus, err := Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })
	result := measure(t, "sns-sqs-fifo-fake", bus, KindAudit)
	result.liveAWS = false
	return result
}

func measure(t *testing.T, backend string, bus Bus, kind Kind) loadResult {
	t.Helper()
	ctx := context.Background()
	total := loadGroups * loadPerGroup
	sent := map[string][]string{}
	var mu sync.Mutex
	start := time.Now()
	var wg sync.WaitGroup
	for g := 0; g < loadGroups; g++ {
		wg.Add(1)
		group := fmt.Sprintf("group-%d", g)
		go func() {
			defer wg.Done()
			local := make([]string, 0, loadPerGroup)
			for i := 0; i < loadPerGroup; i++ {
				id := fmt.Sprintf("%s-%d", group, i)
				err := bus.Publish(ctx, Event{
					ID:      id,
					Kind:    kind,
					Group:   group,
					Payload: []byte(id),
				})
				if err != nil {
					t.Errorf("publish %s: %v", id, err)
					return
				}
				local = append(local, id)
			}
			mu.Lock()
			sent[group] = local
			mu.Unlock()
		}()
	}
	wg.Wait()

	got := map[string][]string{}
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = bus.Consume(readCtx, func(_ context.Context, event Event) error {
			mu.Lock()
			got[event.Group] = append(got[event.Group], event.ID)
			n := 0
			for _, ids := range got {
				n += len(ids)
			}
			if n == total {
				cancel()
			}
			mu.Unlock()
			return nil
		})
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatal("load consume timed out")
	}
	elapsed := time.Since(start)
	ordering := "per-subject-held"
	if backend != "nats-jetstream" {
		ordering = "per-group-held"
	}
	for group, ids := range sent {
		seen := got[group]
		if len(seen) != len(ids) {
			t.Fatalf("%s %s: got %d messages, sent %d", backend, group, len(seen), len(ids))
		}
		for i := range ids {
			if seen[i] != ids[i] {
				t.Fatalf("%s %s reordered at %d: got %s want %s", backend, group, i, seen[i], ids[i])
			}
		}
	}
	return loadResult{
		backend:   backend,
		messages:  total,
		groups:    loadGroups,
		elapsed:   elapsed,
		perSecond: float64(total) / elapsed.Seconds(),
		ordering:  ordering,
		liveAWS:   false,
	}
}
