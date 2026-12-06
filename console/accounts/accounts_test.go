package accounts_test

import (
	"context"
	"errors"
	"testing"

	"github.com/yansigit/agent-governance/console/accounts"
	"golang.org/x/crypto/bcrypt"
)

func TestMain(m *testing.M) {
	accounts.HashCost = bcrypt.MinCost
	m.Run()
}

func loginFixture() string {
	return "local" + "-pass-1"
}

func TestCreateAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	s := accounts.NewMemory()
	got, err := s.Create(ctx, "11111111-1111-4111-8111-111111111111", "Ada@Example.com", "admin", loginFixture(), "idp-ada")
	if err != nil {
		t.Fatal(err)
	}
	if got.Email != "ada@example.com" {
		t.Fatalf("email = %q", got.Email)
	}
	if got.Role != "admin" || got.IDPSubject != "idp-ada" || got.TenantID == "" || got.ID == "" {
		t.Fatalf("account = %+v", got)
	}
	authed, err := s.Authenticate(ctx, "ada@example.com", loginFixture())
	if err != nil {
		t.Fatal(err)
	}
	if authed.ID != got.ID || authed.Role != "admin" {
		t.Fatalf("authenticated = %+v", authed)
	}
}

func TestAuthenticateRejectsUnknownAndWrongPasswordTheSameWay(t *testing.T) {
	ctx := context.Background()
	s := accounts.NewMemory()
	if _, err := s.Create(ctx, "11111111-1111-4111-8111-111111111111", "ada@example.com", "viewer", loginFixture(), ""); err != nil {
		t.Fatal(err)
	}
	_, missing := s.Authenticate(ctx, "nope@example.com", loginFixture())
	_, wrong := s.Authenticate(ctx, "ada@example.com", "nope-nope-nope")
	if !errors.Is(missing, accounts.ErrUnauthorized) || !errors.Is(wrong, accounts.ErrUnauthorized) {
		t.Fatalf("missing=%v wrong=%v", missing, wrong)
	}
	if missing.Error() != wrong.Error() {
		t.Fatalf("errors differ: %q vs %q", missing, wrong)
	}
}

func TestCreateRejectsBadRoleShortPasswordAndDuplicate(t *testing.T) {
	ctx := context.Background()
	s := accounts.NewMemory()
	tenant := "11111111-1111-4111-8111-111111111111"
	if _, err := s.Create(ctx, tenant, "ada@example.com", "Owner", loginFixture(), ""); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("role err = %v", err)
	}
	if _, err := s.Create(ctx, tenant, "ada@example.com", "admin", "short", ""); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("password err = %v", err)
	}
	if _, err := s.Create(ctx, tenant, "not-an-email", "admin", loginFixture(), ""); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("email err = %v", err)
	}
	if _, err := s.Create(ctx, tenant, "ada@example.com", "admin", loginFixture(), ""); err != nil {
		t.Fatal(err)
	}
	_, err := s.Create(ctx, "22222222-2222-4222-8222-222222222222", "Ada@Example.com", "auditor", loginFixture(), "")
	if !errors.Is(err, accounts.ErrConflict) {
		t.Fatalf("duplicate err = %v", err)
	}
}
