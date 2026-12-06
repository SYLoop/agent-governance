package stream

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackpressureKeepsOrderAndAllowsControl(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Push(Item{Op: OpEvent, Body: []byte(`{"n":1}`)}); err != nil {
		t.Fatal(err)
	}
	if err := b.Push(Item{Op: OpEvent, Body: []byte(`{"n":2}`)}); err != nil {
		t.Fatal(err)
	}
	if err := b.Push(Item{Op: OpEvent, Body: []byte(`{"n":3}`)}); !errors.Is(err, ErrBackpressure) {
		t.Fatalf("err = %v", err)
	}
	if err := b.Push(Item{Op: OpAck, Body: []byte(`{"command_id":"c"}`)}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for {
		it, ok := b.Peek()
		if !ok {
			break
		}
		got = append(got, it.Op+string(it.Body))
		b.Pop()
	}
	if len(got) != 3 || got[0] != OpEvent+`{"n":1}` || got[2] != OpAck+`{"command_id":"c"}` {
		t.Fatalf("got %#v", got)
	}
}

func TestReopenKeepsRedactedBytes(t *testing.T) {
	dir := t.TempDir()
	b, err := Open(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"args":"token count is 4096","password":"[REDACTED]"}`)
	if err := b.Push(Item{Op: OpEvent, Body: body}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "outbox.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "token count is 4096") {
		t.Fatalf("disk = %s", raw)
	}
	if strings.Contains(string(raw), "hunter2secret") {
		t.Fatalf("secret on disk: %s", raw)
	}
	again, err := Open(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	it, ok := again.Peek()
	if !ok || string(it.Body) != string(body) {
		t.Fatalf("reopen %#v %v", it, ok)
	}
}
