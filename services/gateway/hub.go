package gateway

import (
	"context"
	"sync"
)

// Hub wakes endpoint long-polls when a kill command is committed.
type Hub struct {
	mu      sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
	gen     map[string]uint64
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{
		waiters: map[string]map[chan struct{}]struct{}{},
		gen:     map[string]uint64{},
	}
}

// Generation is the notify counter for id. A long-poll records it before reading
// the database, then waits only if the counter is unchanged, so a kill that
// landed between the read and the wait is not missed.
func (h *Hub) Generation(id string) uint64 {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gen[id]
}

// Notify wakes every waiter for the endpoint ids.
func (h *Hub) Notify(ids ...string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[string]struct{}{}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		h.gen[id]++
		for ch := range h.waiters[id] {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

// Wait blocks until Notify bumps id past seen, or ctx is done.
func (h *Hub) Wait(ctx context.Context, id string, seen uint64) error {
	if h == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.gen[id] != seen {
		h.mu.Unlock()
		return nil
	}
	set := h.waiters[id]
	if set == nil {
		set = map[chan struct{}]struct{}{}
		h.waiters[id] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.waiters[id], ch)
		if len(h.waiters[id]) == 0 {
			delete(h.waiters, id)
		}
		h.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-ch:
		return nil
	}
}
