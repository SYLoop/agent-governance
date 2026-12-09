// Package subgraph holds what the subgraphs share: the role model, the
// tenant from the token, upstream JSON calls, and the HTTP server wiring.
package subgraph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/SYProds/agent-governance/auth"
)

// Product roles, as in contracts/rbac. Reads of inventory and spend are
// open to every role; audit reads are admin and auditor (console/access).
var (
	AnyRole   = []string{"admin", "approver", "viewer", "auditor"}
	AuditRead = []string{"admin", "auditor"}
)

// Caller returns the verified claims after checking the caller holds one of
// roles and has a tenant. The error is a FORBIDDEN GraphQL error.
func Caller(ctx context.Context, roles []string) (auth.Claims, error) {
	c, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Claims{}, coded("unauthenticated", "UNAUTHENTICATED")
	}
	if c.TenantID == "" {
		return auth.Claims{}, coded("token has no tenant_id claim", "FORBIDDEN")
	}
	if !c.HasAny(roles...) {
		return auth.Claims{}, coded(fmt.Sprintf("requires one of roles %v", roles), "FORBIDDEN")
	}
	return c, nil
}

func coded(msg, code string) *gqlerror.Error {
	return &gqlerror.Error{Message: msg, Extensions: map[string]any{"code": code}}
}

// Upstream is a JSON REST API the subgraph adapts.
type Upstream struct {
	BaseURL string
	Client  *http.Client
}

// NewUpstream returns an upstream with a bounded timeout.
func NewUpstream(base string) Upstream {
	return Upstream{BaseURL: base, Client: &http.Client{Timeout: 5 * time.Second}}
}

// Get decodes GET BaseURL+path into dst. 404 returns found=false.
func (u Upstream) Get(ctx context.Context, path string, hdr map[string]string, dst any) (found bool, err error) {
	return u.do(ctx, http.MethodGet, path, nil, hdr, dst)
}

// Post sends body as JSON to BaseURL+path and decodes the 200 response into dst.
func (u Upstream) Post(ctx context.Context, path string, body, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	_, err = u.do(ctx, http.MethodPost, path, bytes.NewReader(raw), map[string]string{"Content-Type": "application/json"}, dst)
	return err
}

func (u Upstream) do(ctx context.Context, method, path string, body io.Reader, hdr map[string]string, dst any) (found bool, err error) {
	req, err := http.NewRequestWithContext(ctx, method, u.BaseURL+path, body)
	if err != nil {
		return false, err
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := u.Client.Do(req)
	if err != nil {
		return false, coded("upstream unavailable", "UPSTREAM_UNAVAILABLE")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return false, coded(fmt.Sprintf("upstream status %d: %s", resp.StatusCode, b), "UPSTREAM_ERROR")
	}
	return true, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(dst)
}

// Handler serves schema at /query behind the verifier, and /healthz open.
func Handler(es graphql.ExecutableSchema, v *auth.Verifier) http.Handler {
	srv := handler.New(es)
	srv.AddTransport(transport.POST{})
	srv.Use(extension.FixedComplexityLimit(500))
	mux := http.NewServeMux()
	mux.Handle("POST /query", v.Middleware(srv))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return mux
}
