//go:build integration

package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/store"
)

func TestEnrolmentTokenSingleUseAndCertRevocation(t *testing.T) {
	reset(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Local", "oss", 30, now)
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateTenant(ctx, "bea", "Other", "oss", 30, now)
	if err != nil {
		t.Fatal(err)
	}

	valid, err := db.CreateEnrolmentToken(ctx, tenant.ID, "ada", now.Add(15*time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	n, err := db.CountVisible(ctx, other.ID, "enrolment_tokens")
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("other tenant sees %d tokens", n)
	}

	issue := func(serial string) func(string, string) (store.IssuedCert, error) {
		return func(tenantID, endpointID string) (store.IssuedCert, error) {
			return store.IssuedCert{
				Serial: serial, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
			}, nil
		}
	}
	ep, issued, err := db.EnrolWithToken(ctx, valid, registry.NewEndpoint{
		Hostname: "devbox", OS: "linux", EndpointVersion: "0.1.0",
	}, now, issue("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"))
	if err != nil {
		t.Fatal(err)
	}
	if ep.TenantID != tenant.ID || issued.Serial == "" {
		t.Fatalf("endpoint %+v issued %+v", ep, issued)
	}
	_, _, err = db.EnrolWithToken(ctx, valid, registry.NewEndpoint{
		Hostname: "otherbox", OS: "linux", EndpointVersion: "0.1.0",
	}, now, issue("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"))
	if !errors.Is(err, store.ErrTokenUsed) {
		t.Fatalf("reused token err = %v", err)
	}

	expired, err := db.CreateEnrolmentToken(ctx, tenant.ID, "ada", now.Add(-time.Second), now)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = db.EnrolWithToken(ctx, expired, registry.NewEndpoint{
		Hostname: "stale", OS: "linux", EndpointVersion: "0.1.0",
	}, now, issue("cccccccccccccccccccccccccccccccc"))
	if !errors.Is(err, store.ErrTokenExpired) {
		t.Fatalf("expired token err = %v", err)
	}
	_, _, err = db.EnrolWithToken(ctx, expired, registry.NewEndpoint{
		Hostname: "stale", OS: "linux", EndpointVersion: "0.1.0",
	}, now, issue("dddddddddddddddddddddddddddddddd"))
	if !errors.Is(err, store.ErrTokenExpired) {
		t.Fatalf("expired token consumed err = %v", err)
	}

	_, _, err = db.EnrolWithToken(ctx, "agtok_not-a-real-token-padding-padding-pad", registry.NewEndpoint{
		Hostname: "nope", OS: "linux", EndpointVersion: "0.1.0",
	}, now, issue("eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"))
	if !errors.Is(err, store.ErrTokenInvalid) {
		t.Fatalf("unknown token err = %v", err)
	}

	got, err := db.ActiveCert(ctx, tenant.ID, ep.ID, issued.Serial, now)
	if err != nil || got != ep.ID {
		t.Fatalf("active = %s %v", got, err)
	}
	if err := db.RevokeCert(ctx, tenant.ID, "ada", issued.Serial, now); err != nil {
		t.Fatal(err)
	}
	_, err = db.ActiveCert(ctx, tenant.ID, ep.ID, issued.Serial, now)
	if !errors.Is(err, store.ErrCertRevoked) {
		t.Fatalf("revoked cert err = %v", err)
	}

	fresh, err := db.CreateEnrolmentToken(ctx, tenant.ID, "ada", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	ep2, issued2, err := db.EnrolWithToken(ctx, fresh, registry.NewEndpoint{
		Hostname: "rotatebox", OS: "linux", EndpointVersion: "0.1.0",
	}, now, issue("ffffffffffffffffffffffffffffffff"))
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := db.RotateCert(ctx, tenant.ID, "ada", ep2.ID, issued2.Serial, now, func() (store.IssuedCert, error) {
		return store.IssuedCert{Serial: "99999999999999999999999999999999", NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ActiveCert(ctx, tenant.ID, ep2.ID, issued2.Serial, now)
	if !errors.Is(err, store.ErrCertRevoked) {
		t.Fatalf("rotated old cert err = %v", err)
	}
	if _, err := db.ActiveCert(ctx, tenant.ID, ep2.ID, rotated.Serial, now); err != nil {
		t.Fatal(err)
	}
}

func TestEnrolmentTokenConsumeIsSingleWinner(t *testing.T) {
	reset(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Local", "oss", 30, now)
	if err != nil {
		t.Fatal(err)
	}
	token, err := db.CreateEnrolmentToken(ctx, tenant.ID, "ada", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, _, errs[n] = db.EnrolWithToken(ctx, token, registry.NewEndpoint{
				Hostname: "host-" + string(rune('a'+n)), OS: "linux", EndpointVersion: "0.1.0",
			}, now, func(string, string) (store.IssuedCert, error) {
				serial := "11111111111111111111111111111111"
				if n == 1 {
					serial = "22222222222222222222222222222222"
				}
				return store.IssuedCert{Serial: serial, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour)}, nil
			})
		}(i)
	}
	wg.Wait()
	wins, used := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, store.ErrTokenUsed):
			used++
		default:
			t.Fatalf("concurrent enrol err = %v (results %v)", err, errs)
		}
	}
	if wins != 1 || used != 1 {
		t.Fatalf("wins=%d used=%d errs=%v", wins, used, errs)
	}
}
