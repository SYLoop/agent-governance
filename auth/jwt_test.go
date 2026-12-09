package auth_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/auth/authtest"
)

const (
	iss = "https://issuer.test/"
	aud = "https://api.agent-governance.test"
)

type jwksServer struct {
	*httptest.Server
	body atomic.Value // []byte
	down atomic.Bool
	hits atomic.Int32
}

func newJWKS(t *testing.T, i *authtest.Issuer) *jwksServer {
	t.Helper()
	s := &jwksServer{}
	set(t, s, i)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		if s.down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(s.body.Load().([]byte))
	}))
	t.Cleanup(s.Close)
	return s
}

func set(t *testing.T, s *jwksServer, i *authtest.Issuer) {
	t.Helper()
	b, err := i.JWKS()
	if err != nil {
		t.Fatal(err)
	}
	s.body.Store(b)
}

func issuer(t *testing.T, kid string) *authtest.Issuer {
	t.Helper()
	i, err := authtest.New(kid)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func mint(t *testing.T, i *authtest.Issuer, mod func(*authtest.Token)) string {
	t.Helper()
	tk := authtest.Token{Issuer: iss, Audience: aud, Subject: "auth0|u1", TenantID: "t1", Roles: []string{"viewer"}, TTL: time.Minute}
	if mod != nil {
		mod(&tk)
	}
	s, err := i.Mint(tk)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func verifier(t *testing.T, url string) *auth.Verifier {
	t.Helper()
	v, err := auth.NewVerifier(auth.Config{Issuer: iss, Audience: aud, JWKSURL: url, RefreshEvery: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVerifyAcceptsAndRejects(t *testing.T) {
	i := issuer(t, "k1")
	srv := newJWKS(t, i)
	v := verifier(t, srv.URL)
	ctx := context.Background()

	c, err := v.Verify(ctx, mint(t, i, nil))
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if c.Subject != "auth0|u1" || c.TenantID != "t1" || !c.HasAny("viewer") || c.HasAny("admin") {
		t.Fatalf("claims = %+v", c)
	}

	other := issuer(t, "k1") // same kid, different key: a forged signature
	alg := mint(t, i, nil)
	parts := strings.Split(alg, ".")
	parts[0] = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"k1"}`))
	cases := map[string]string{
		"wrong audience":  mint(t, i, func(tk *authtest.Token) { tk.Audience = "https://other" }),
		"wrong issuer":    mint(t, i, func(tk *authtest.Token) { tk.Issuer = "https://evil/" }),
		"expired":         mint(t, i, func(tk *authtest.Token) { tk.TTL = -time.Hour }),
		"forged key":      mint(t, other, nil),
		"alg none":        strings.Join(parts[:2], ".") + ".",
		"garbage":         "not.a.jwt",
		"unknown kid":     mint(t, issuer(t, "k9"), nil),
		"empty":           "",
		"signature strip": strings.Join(parts[:2], ".") + "." + strings.Split(alg, ".")[2][:10],
	}
	for name, tok := range cases {
		if _, err := v.Verify(ctx, tok); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want ErrUnauthenticated", name, err)
		}
	}
}

func TestKeyRotationAndOutage(t *testing.T) {
	old := issuer(t, "k1")
	srv := newJWKS(t, old)
	v := verifier(t, srv.URL)
	ctx := context.Background()
	if _, err := v.Verify(ctx, mint(t, old, nil)); err != nil {
		t.Fatal(err)
	}

	// Rotation: an unknown kid refetches the JWKS.
	rotated := issuer(t, "k2")
	set(t, srv, rotated)
	if _, err := v.Verify(ctx, mint(t, rotated, nil)); err != nil {
		t.Fatalf("rotated key rejected: %v", err)
	}

	// Outage: the provider is down. Cached keys still verify; a token that
	// needs a fresh JWKS fails closed.
	srv.down.Store(true)
	if _, err := v.Verify(ctx, mint(t, rotated, nil)); err != nil {
		t.Fatalf("cached-key token rejected during outage: %v", err)
	}
	if _, err := v.Verify(ctx, mint(t, issuer(t, "k3"), nil)); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("new-key token during outage: err = %v, want fail closed", err)
	}
}

func TestRefetchIsRateLimited(t *testing.T) {
	i := issuer(t, "k1")
	srv := newJWKS(t, i)
	v, err := auth.NewVerifier(auth.Config{Issuer: iss, Audience: aud, JWKSURL: srv.URL, RefreshEvery: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	stranger := issuer(t, "kx")
	for range 5 {
		_, _ = v.Verify(context.Background(), mint(t, stranger, nil))
	}
	if got := srv.hits.Load(); got != 1 {
		t.Fatalf("JWKS fetched %d times for repeated unknown kid, want 1", got)
	}
}

func TestMiddleware(t *testing.T) {
	i := issuer(t, "k1")
	v := verifier(t, newJWKS(t, i).URL)
	h := v.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := auth.FromContext(r.Context())
		_, _ = w.Write([]byte(c.TenantID))
	}))
	for name, hdr := range map[string]string{
		"no token":    "",
		"basic":       "Basic Zm9vOmJhcg==",
		"bad token":   "Bearer nope",
		"expired":     "Bearer " + mint(t, i, func(tk *authtest.Token) { tk.TTL = -time.Hour }),
		"wrong aud":   "Bearer " + mint(t, i, func(tk *authtest.Token) { tk.Audience = "x" }),
		"bearer only": "Bearer ",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if hdr != "" {
			req.Header.Set("Authorization", hdr)
		}
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+mint(t, i, nil))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "t1" {
		t.Fatalf("valid: %d %q", rec.Code, rec.Body.String())
	}
}
