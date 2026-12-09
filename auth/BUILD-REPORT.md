# Auth0 add-on build report

Design: `docs/design-auth0-addon.md` on branch `docs/gap-addons-2026-12-07`.

**Status: built up to the Auth0 tenant gate. Blocked.** No Auth0 tenant exists. Creating one is a user step, and the builder did not create it. Every acceptance criterion that needs a live tenant is marked below as blocked, not claimed.

## What was built

| Part | Where |
|---|---|
| JWT verifier (RS256 only, cached JWKS, rate-limited refetch, fails closed for unknown keys) | `auth/jwt.go`. Shared with the federation add-on. |
| Control-plane bearer auth with a role table for all 49 routes, tenant binding, and a dual mode for migration | `services/api/authz.go`, `services/api/server.go`, `services/api/cmd/controlplane/main.go` |
| Auth method metric `governance_api_auth_requests_total{method="jwt"\|"legacy_header"}` | `services/policy/metrics/metrics.go` |
| Console login: authorization code with PKCE S256. The code is exchanged on the server, the access token is verified, and a console session is created from the `tenant_id` and `roles` claims. `auth.login` and `auth.login_denied` are written to the audit log with the token subject. | `console/oidc.go`, `console/http.go`, `console/cmd/console/main.go` |
| Auth0 Terraform module: tenant settings, API (RS256, 900 s tokens), 4 roles, console regular-web client, M2M clients with grants, database connection with sign-up disabled, attack protection, 2 Actions | `deploy/terragrunt/modules/auth0/` |
| Actions: post-login adds `tenant_id` and `roles` and denies users with no tenant. Credentials-exchange adds the M2M client's tenant and roles. | `deploy/terragrunt/modules/auth0/actions/` |
| Live units for dev and prod (identical apart from `env.hcl`) | `deploy/terragrunt/live/{dev,prod}/auth0/` |
| Runbook and migration log | `auth/RUNBOOK.md`, `docs/auth-migration.md` |

## Acceptance criteria

| Criterion | Status | Evidence |
|---|---|---|
| A real user signs in through Universal Login, and the token carries `tenant_id` and `roles` | **Blocked: needs a tenant.** The code path is tested against a fake IdP. | `console/oidc_test.go` `TestOIDCLoginCreatesSessionFromClaims`: `/auth/login` redirects with `code_challenge_method=S256`. The fake token endpoint checks the verifier against the challenge. The session shows the tenant and the highest console role. State is single use. |
| API rejects wrong audience, expired token, wrong role, and no token | **Done** (tests) | `services/api/authz_test.go` `TestBearerRejections`, 15 cases: no token → 401, wrong audience → 401, expired → 401, forged signature → 401, no tenant claim → 403, viewer writes policy → 403, viewer reads audit → 403, unknown role → 403, service engages kill switch → 403, other tenant in path or query → 403, valid viewer → 200. Console: `TestOIDCLoginRejections` covers unknown state, bad code, wrong audience, expired, no tenant, and no console role. |
| One service client uses M2M tokens and calls the API | **Blocked: needs a tenant.** Tested with a locally signed token that has the same claims. | `services/api/auth_integration_test.go` `TestBearerAuthEndToEnd` runs against Postgres. A `service` token for `endpoint-agent@clients` enrols an endpoint, and the audit actor equals the token subject. |
| Migration log records at least one client moved, and the header path is removed or its users are named with dates | **Blocked.** 0 moved. Remaining users are named, with the date "TBD after tenant exists". | `docs/auth-migration.md`. The dual mode is tested in `TestLegacyHeadersDuringMigration`: header-only calls are counted as `legacy_header`, and a bad bearer token is never downgraded to the header path. |
| Login and failed login appear in the audit log, correlated by user id | **Done for the console path** (tests). Auth0's own failed-login log export needs a tenant. | `TestOIDCLoginCreatesSessionFromClaims` checks the `auth.login` actor `auth0\|alice`. `TestOIDCLoginRejections` checks for one `auth.login_denied` entry. |
| Auth0 outage drill: a cached-key token succeeds and a new-key token fails closed | **Done against a local JWKS server.** Against real Auth0 it is blocked. | `auth/jwt_test.go` `TestKeyRotationAndOutage`. `TestBearerAuthEndToEnd` outage step with the JWKS server stopped: cached kid → 200, new kid → 401. |

## Commands run (local, this branch)

```
go test ./auth/... ./console/... ./services/api/... ./testrig/... -count=1                         ok
GOVERNANCE_TEST_DATABASE_URL=... go test -tags integration ./services/api/ ./console/ -count=1      ok
node --test deploy/terragrunt/modules/auth0/actions/actions.test.js                                  5/5 pass
deploy/terragrunt/scripts/check.sh   auth0 module: tofu validate ok, tofu test 6/6 pass; fmt, dev/prod parity ok
golangci-lint v2.15.0 run (auth, console, services/api, services/policy)                             0 issues
GOWORK=off go build/vet in auth, console, services/api, services/policy                              ok
make fmt-check                                                                                        ok
```

Not run locally:
- `tflint` with the AWS ruleset, because the sandbox proxy blocks the ruleset download. CI runs it.
- `govulncheck`, because the local binary does not support Go 1.27. CI runs it.

CI results are linked in the pull request.

## Deviations from the design

- **No API keys existed.** Before this change, the control plane trusted an `X-Tenant-ID` header and the console used local passwords. The migration is therefore off header trust and off local passwords.
- **Fixed Auth0 paths.** The console uses Auth0's fixed `/authorize` and `/oauth/token` paths instead of OIDC discovery. This is marked `shortcut:` in `console/oidc.go`.
- **One console role per session.** The console session holds one role, the highest console role in the token. This matches the existing console session model.
- **In-memory login state.** In-flight login state lives in process memory, like console sessions. A restart drops logins that are in progress.

## User steps to unblock

1. Create the Auth0 tenant(s): `agent-governance-dev` (and prod when wanted).
2. Create a Management API M2M application for Terraform. Export `AUTH0_CLIENT_ID` and `AUTH0_CLIENT_SECRET` in the shell, and never commit them.
3. Replace the placeholder `auth0_domain`, `auth0_api_identifier` and `console_base_url` values in `deploy/terragrunt/live/<env>/env.hcl`.
4. Run `terragrunt plan`, then `terragrunt apply`, from `deploy/terragrunt/live/dev/auth0`. See `auth/RUNBOOK.md`.

After that, the builder can finish the blocked rows: a real login, M2M for the endpoint agent, the first migration log entry, and the outage drill against Auth0.
