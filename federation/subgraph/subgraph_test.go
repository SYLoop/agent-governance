package subgraph_test

import (
	"context"
	"testing"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/federation/subgraph"
)

func TestCaller(t *testing.T) {
	ctx := context.Background()
	with := func(c auth.Claims) context.Context { return auth.WithClaims(ctx, c) }
	cases := []struct {
		name  string
		ctx   context.Context
		roles []string
		code  string
	}{
		{"no claims", ctx, subgraph.AnyRole, "UNAUTHENTICATED"},
		{"no tenant", with(auth.Claims{Roles: []string{"admin"}}), subgraph.AnyRole, "FORBIDDEN"},
		{"unknown role", with(auth.Claims{TenantID: "t", Roles: []string{"contractor"}}), subgraph.AnyRole, "FORBIDDEN"},
		{"viewer reads audit", with(auth.Claims{TenantID: "t", Roles: []string{"viewer"}}), subgraph.AuditRead, "FORBIDDEN"},
		{"approver reads audit", with(auth.Claims{TenantID: "t", Roles: []string{"approver"}}), subgraph.AuditRead, "FORBIDDEN"},
		{"viewer reads inventory", with(auth.Claims{TenantID: "t", Roles: []string{"viewer"}}), subgraph.AnyRole, ""},
		{"auditor reads audit", with(auth.Claims{TenantID: "t", Roles: []string{"auditor"}}), subgraph.AuditRead, ""},
		{"admin reads audit", with(auth.Claims{TenantID: "t", Roles: []string{"viewer", "admin"}}), subgraph.AuditRead, ""},
	}
	for _, tc := range cases {
		_, err := subgraph.Caller(tc.ctx, tc.roles)
		if tc.code == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			}
			continue
		}
		ge, ok := err.(*gqlerror.Error)
		if !ok || ge.Extensions["code"] != tc.code {
			t.Errorf("%s: err = %v, want code %s", tc.name, err, tc.code)
		}
	}
}
