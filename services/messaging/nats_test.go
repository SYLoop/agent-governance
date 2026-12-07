package messaging

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
)

func startNATS(t *testing.T) *server.Server {
	t.Helper()
	opts := &server.Options{
		Host:      "127.0.0.1",
		Port:      -1,
		JetStream: true,
		StoreDir:  t.TempDir(),
		NoLog:     true,
		NoSigs:    true,
	}
	ns, err := server.NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	ns.Start()
	if !ns.ReadyForConnections(5 * time.Second) {
		ns.Shutdown()
		t.Fatal("embedded nats server did not accept connections")
	}
	t.Cleanup(func() {
		ns.Shutdown()
		ns.WaitForShutdown()
	})
	return ns
}

func TestNATSRoundTrip(t *testing.T) {
	ns := startNATS(t)
	ctx := context.Background()
	bus, err := Open(ctx, Config{
		Backend: BackendNATS,
		NATS: NATSConfig{
			URL:        ns.ClientURL(),
			MaxDeliver: 5,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })

	event := Event{ID: "k1", Kind: KindKill, TenantID: "tenant-a", Group: "ep-1", Payload: []byte("stop")}
	if err := bus.Publish(ctx, event); err != nil {
		t.Fatal(err)
	}

	got := make(chan Event, 1)
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	errc := make(chan error, 1)
	go func() {
		errc <- bus.Consume(readCtx, func(_ context.Context, event Event) error {
			got <- event
			cancel()
			return nil
		})
	}()

	select {
	case event := <-got:
		if event.ID != "k1" || event.Kind != KindKill || string(event.Payload) != "stop" || event.Group != "ep-1" {
			t.Fatalf("event = %+v", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the event")
	}
	cancel()
	select {
	case err := <-errc:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("consumer did not return after cancel")
	}
}

func TestNATSDeadLettersAfterMaxDeliver(t *testing.T) {
	ns := startNATS(t)
	ctx := context.Background()
	bus, err := Open(ctx, Config{
		Backend: BackendNATS,
		NATS:    NATSConfig{URL: ns.ClientURL(), MaxDeliver: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Close() })

	event := Event{ID: "bad-1", Kind: KindApproval, TenantID: "tenant-a", Group: "hold-1", Payload: []byte("hold")}
	if err := bus.Publish(ctx, event); err != nil {
		t.Fatal(err)
	}

	reads := 0
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = bus.Consume(readCtx, func(context.Context, Event) error {
		reads++
		if reads >= 2 {
			cancel()
		}
		return errors.New("handler failed")
	})
	if reads != 2 {
		t.Fatalf("deliveries = %d, want 2", reads)
	}

	dlq, ok := bus.(interface {
		ConsumeDLQ(context.Context, func(context.Context, Event) error) error
	})
	if !ok {
		t.Fatal("nats bus must expose ConsumeDLQ")
	}
	got := make(chan Event, 1)
	dlqCtx, dlqCancel := context.WithCancel(context.Background())
	defer dlqCancel()
	go func() {
		_ = dlq.ConsumeDLQ(dlqCtx, func(_ context.Context, event Event) error {
			got <- event
			dlqCancel()
			return nil
		})
	}()
	select {
	case event := <-got:
		if event.ID != "bad-1" || string(event.Payload) != "hold" {
			t.Fatalf("dlq event = %+v", event)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the dead-letter event")
	}
}
