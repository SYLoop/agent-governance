package audit

import (
	"context"
	"testing"
	"time"
)

type writerFunc func(context.Context, string, string, string, string, []byte, time.Time) error

func (f writerFunc) Append(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	return f(ctx, tenantID, actor, action, target, payload, at)
}

func TestWriterRecordsPayload(t *testing.T) {
	var got []byte
	var w Writer = writerFunc(func(_ context.Context, _, _, _, _ string, payload []byte, _ time.Time) error {
		got = payload
		return nil
	})
	payload := []byte(`{"kind":"spend"}`)
	if err := w.Append(context.Background(), "t", "ada", "spend.record", "sess-1", payload, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("payload = %s", got)
	}
}
