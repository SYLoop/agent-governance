package api

import (
	"context"
	"errors"
	"testing"

	"github.com/yansigit/agent-governance/services/messaging"
)

type recordPublisher struct {
	events []messaging.Event
	err    error
}

func (r *recordPublisher) Publish(_ context.Context, event messaging.Event) error {
	r.events = append(r.events, event)
	return r.err
}

func TestEmitSkipsNilPublisher(t *testing.T) {
	s := &Server{}
	s.emit(context.Background(), messaging.Event{ID: "1", Kind: messaging.KindKill, Group: "g"})
}

func TestEmitRecordsPublishError(t *testing.T) {
	rec := &recordPublisher{err: errors.New("bus down")}
	s := &Server{Events: rec}
	s.emit(context.Background(), messaging.Event{ID: "evt-1", Kind: messaging.KindAudit, Group: "tenant-a"})
	if len(rec.events) != 1 || rec.events[0].ID != "evt-1" || rec.events[0].Kind != messaging.KindAudit {
		t.Fatalf("events = %+v", rec.events)
	}
}
