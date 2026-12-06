// Package stream is the endpoint outbound queue.
// Events are capped. Kill acks and local-stop reports can still be queued
// when the event cap is full, up to a small extra ceiling, so a burst of
// tool calls cannot block a kill from being reported.
package stream

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

const (
	// OpEvent is a redacted session event.
	OpEvent = "event"
	// OpAck confirms a kill command.
	OpAck = "ack"
	// OpLocalStop records an agentctl stop with the control plane.
	OpLocalStop = "local-stop"

	extraControl = 64
)

// ErrBackpressure means the event cap is full and the caller should retry later.
var ErrBackpressure = errors.New("event buffer full")

// Item is one queued control-plane call. Body is JSON.
type Item struct {
	Op   string          `json:"op"`
	Body json.RawMessage `json:"body"`
}

// Buffer is a durable FIFO. A full event cap returns ErrBackpressure.
type Buffer struct {
	dir    string
	max    int
	mu     sync.Mutex
	items  []Item
	events int
}

// Open loads dir/outbox.jsonl. max is the event cap. Values below 1 become 1000.
func Open(dir string, max int) (*Buffer, error) {
	if max < 1 {
		max = 1000
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	b := &Buffer{dir: dir, max: max}
	if err := b.load(); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *Buffer) lock()   { b.mu.Lock() }
func (b *Buffer) unlock() { b.mu.Unlock() }

// Push appends it. Event ops fail with ErrBackpressure at the cap.
func (b *Buffer) Push(it Item) error {
	b.lock()
	defer b.unlock()
	if it.Op == OpEvent && b.events >= b.max {
		return ErrBackpressure
	}
	if len(b.items) >= b.max+extraControl {
		return ErrBackpressure
	}
	it.Body = append([]byte(nil), it.Body...)
	b.items = append(b.items, it)
	if it.Op == OpEvent {
		b.events++
	}
	if err := b.persist(); err != nil {
		b.items = b.items[:len(b.items)-1]
		if it.Op == OpEvent {
			b.events--
		}
		return err
	}
	return nil
}

// Peek returns a copy of the head without removing it.
func (b *Buffer) Peek() (Item, bool) {
	b.lock()
	defer b.unlock()
	if len(b.items) == 0 {
		return Item{}, false
	}
	it := b.items[0]
	it.Body = append([]byte(nil), it.Body...)
	return it, true
}

// Pop removes the head. It is a no-op when the buffer is empty.
func (b *Buffer) Pop() {
	b.lock()
	defer b.unlock()
	if len(b.items) == 0 {
		return
	}
	if b.items[0].Op == OpEvent && b.events > 0 {
		b.events--
	}
	b.items = b.items[1:]
	_ = b.persist()
}

// Len is the number of queued items.
func (b *Buffer) Len() int {
	b.lock()
	defer b.unlock()
	return len(b.items)
}

func (b *Buffer) load() error {
	raw, err := os.ReadFile(b.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var it Item
		if err := dec.Decode(&it); err != nil {
			return err
		}
		b.items = append(b.items, it)
		if it.Op == OpEvent {
			b.events++
		}
	}
	return nil
}

func (b *Buffer) persist() error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, it := range b.items {
		if err := enc.Encode(it); err != nil {
			return err
		}
	}
	tmp := b.path() + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, b.path())
}

func (b *Buffer) path() string {
	return filepath.Join(b.dir, "outbox.jsonl")
}
