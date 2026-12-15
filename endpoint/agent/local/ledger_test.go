package local

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func openTestLedger(t *testing.T) (*Ledger, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.db")
	l, err := OpenLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, path
}

func TestLedgerAppendVerify(t *testing.T) {
	ctx := context.Background()
	l, _ := openTestLedger(t)
	for i := 0; i < 3; i++ {
		if err := l.Append(ctx, TenantID, "hook", "enforcement.decision", "s1", []byte(`{"n":1}`), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	res, err := l.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Entries != 3 || res.HighWater != 3 || res.Head == "" {
		t.Fatalf("verify = %+v", res)
	}
}

func TestLedgerRedactsBeforeWrite(t *testing.T) {
	ctx := context.Background()
	l, _ := openTestLedger(t)
	secret := "ghp_" + strings.Repeat("a", 36)
	payload := []byte(`{"command":"curl -H 'Authorization: Bearer abcdefghijkl' https://x.test?token=` + secret + `"}`)
	if err := l.Append(ctx, TenantID, "hook", "enforcement.decision", "s1", payload, time.Now()); err != nil {
		t.Fatal(err)
	}
	recs, err := l.Records(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(recs[0].Payload, secret) || strings.Contains(recs[0].Payload, "abcdefghijkl") {
		t.Fatalf("secret reached the ledger: %s", recs[0].Payload)
	}
	if res, _ := l.Verify(ctx); !res.OK {
		t.Fatalf("redacted payload must still verify: %+v", res)
	}
}

func TestLedgerDetectsEditAndTruncation(t *testing.T) {
	ctx := context.Background()
	l, path := openTestLedger(t)
	for i := 0; i < 4; i++ {
		if err := l.Append(ctx, TenantID, "hook", "a", "t", []byte(`{}`), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.Exec(`UPDATE ledger SET payload='{"x":1}' WHERE seq=2`); err != nil {
		t.Fatal(err)
	}
	res, err := l.Verify(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Problem, "seq 2") {
		t.Fatalf("edit not detected: %+v", res)
	}
	if _, err := raw.Exec(`UPDATE ledger SET payload='{}' WHERE seq=2`); err != nil {
		t.Fatal(err)
	}
	if res, _ := l.Verify(ctx); !res.OK {
		t.Fatalf("restored chain should verify: %+v", res)
	}
	if _, err := raw.Exec(`DELETE FROM ledger WHERE seq=4`); err != nil {
		t.Fatal(err)
	}
	res, _ = l.Verify(ctx)
	if res.OK || !strings.Contains(res.Problem, "truncated") {
		t.Fatalf("tail truncation not detected: %+v", res)
	}
}

func TestLedgerConcurrentAppendsFromTwoHandles(t *testing.T) {
	ctx := context.Background()
	l1, path := openTestLedger(t)
	l2, err := OpenLedger(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l2.Close() }()
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 20; i++ {
		for _, l := range []*Ledger{l1, l2} {
			wg.Add(1)
			go func(l *Ledger) {
				defer wg.Done()
				errs <- l.Append(ctx, TenantID, "hook", "a", "t", []byte(`{}`), time.Now())
			}(l)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	res, err := l1.Verify(ctx)
	if err != nil || !res.OK || res.Entries != 40 {
		t.Fatalf("verify = %+v err %v", res, err)
	}
}
