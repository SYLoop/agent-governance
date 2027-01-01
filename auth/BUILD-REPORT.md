# Auth0 add-on build report

Design: [`design-auth0-addon.md`](https://github.com/SYLoop/agent-governance/blob/fdda1f362a0bcba6375b7f82e397932ac9bd6ff4/docs/design-auth0-addon.md) on branch `docs/gap-addons-2026-12-07`.

**Status: done in dev.** All acceptance criteria were checked live on 2026-12-09 against the Auth0 dev tenant `dev-q7pl11xaw2kn55eo.us.auth0.com` (US). The tenant was created with the user's approval and applied from this module with OpenTofu. Prod is not created.

Live setup: control plane on `127.0.0.1:19280` with `AUTH_ISSUER=https://dev-q7pl11xaw2kn55eo.us.auth0.com/`, `AUTH_AUDIENCE=https://api.dev.agent-governance.example`, `GOVERNANCE_AUTH_ALLOW_LEGACY=true`. Console on `localhost:8090` with OIDC on. Both read the JWKS through a local pass-through proxy to Auth0, so the drill could cut it off. Product tenant `873f8246-704a-49ac-aaef-7609f4808dae`.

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
| A real user signs in through Universal Login, and the token carries `tenant_id` and `roles` | **Done (live)** | Playwright drove `localhost:8090/auth/login` → Universal Login → `/auth/callback` → `/` for `console-admin@example.com` (role `admin`, `app_metadata.tenant_id` set). The console shows subject `auth0\|6b19823a5337196bc0bf052c`, role `admin`, and the endpoint enrolled below. Auth0 log: `s` "Successful login event", then `seacft`. Tests: `TestOIDCLoginCreatesSessionFromClaims`. |
| API rejects wrong audience, expired token, wrong role, and no token | **Done** (tests, plus live 401 and 403 below) | `services/api/authz_test.go` `TestBearerRejections`, 15 cases. Console: `TestOIDCLoginRejections`. Live: the M2M token with no roles claim got 403 `requires one of roles [service admin]`, and an unknown-key token got 401. |
| One service client uses M2M tokens and calls the API | **Done (live)** | Client `endpoint-agent` (`xkQ934OMKJIeu7u10D1JLQFNRjY3cIaU`). Token claims: `sub` `xkQ934OMKJIeu7u10D1JLQFNRjY3cIaU@clients`, `tenant_id` `873f8246-…`, `https://agent-governance/roles` `["service"]`. `POST /v1/tenants/873f8246-…/endpoints` → 201, endpoint `1343a470-4acc-4a51-a4b5-00546e437ef7`. Audit row `endpoint.enroll`, actor `xkQ934OMKJIeu7u10D1JLQFNRjY3cIaU@clients`. Then the real agent binary (`endpoint/agent`, new `-token-url` flags) polled the control plane for 20 s: `governance_api_auth_requests_total{method="jwt"}` 7 → 16, no `legacy_header` series. |
| Migration log records at least one client moved, and the header path is removed or its users are named with dates | **Done** | `docs/auth-migration.md`: endpoint agent `done (dev)` on 2026-12-09 with evidence. Remaining header users are named. Their dates are TBD, because no owner has scheduled them. |
| Login and failed login appear in the audit log, correlated by user id | **Done (live)** | Auth0 logs, in order: `s` console-admin (success); `fp` "Wrong email or password." console-admin; `f` "This account has no product tenant. Ask an admin to provision it." no-tenant@example.com (post-login Action deny). Console audit: `auth.login` actor `auth0\|6b19823a5337196bc0bf052c` `{"detail":"admin","method":"oidc"}`; `auth.login_denied` actor `auth0\|6b19823b3a69775c18dedf8c` `{"detail":"no console role","method":"oidc"}` (a user with a tenant and no role). A user with no tenant is denied at Auth0 and has no product tenant to audit under. The console shows "The identity provider refused the sign-in." for them. |
| Auth0 outage drill: a cached-key token succeeds and a new-key token fails closed | **Done (live)** | 1. token A, kid `2yy6N7w0EsNl6v2t5yA4x`, JWKS up → 200. 2. JWKS cut off. 3. token A → 200 (cached). 4. `POST /api/v2/keys/signing/rotate`. 5. token B, kid `DmnwyNJSb3Ejoe5R9bzBm` → 200: Auth0 had already published this next key, so it was cached. 7. JWKS still cut off; second rotation. 9. token C, kid `JeGID8BhIzquAVjoNZeYX`, never cached → **401**. 10. JWKS back → token C 200 within the 1-minute refetch limit. Tests: `TestKeyRotationAndOutage`, `TestBearerAuthEndToEnd`. |

## Bugs the live run found (fixed here)

1. **Auth0 drops a claim named `roles`.** A plain `roles` claim never reached the token, so every token had no roles (403). Fix: the claim is `https://agent-governance/roles` in both Actions, `auth/jwt.go` and `auth/authtest`.
2. **The credentials-exchange Action denied Terraform.** It ran for Terraform's own Management API token, found no product tenant, and denied it, which locked Terraform out. Fix: the Action acts only when the audience equals the Action secret `API_IDENTIFIER`. Recovery on the live tenant: the trigger binding was removed once in the dashboard, then re-applied by Terraform.
3. **Default connections were enabled on our clients.** A new Auth0 tenant enables `Username-Password-Authentication` (open sign-up) and `google-oauth2` on every client and makes that database the default directory. Universal Login therefore looked users up in the wrong database ("Wrong email or password", then "Invalid connection"). Fix: tenant `flags.enable_client_connections = false`, `default_directory = agent-governance-users`, and clients depend on the tenant. The two default connections were removed from the console and M2M clients on the live tenant once, with the Management API. See `auth/RUNBOOK.md`.

## Commands run (local, this branch)

```
go test ./auth/... ./console/... ./services/api/... ./testrig/... -count=1                         ok
GOVERNANCE_TEST_DATABASE_URL=... go test -tags integration ./services/api/ ./console/ -count=1      ok
node --test deploy/terragrunt/modules/auth0/actions/actions.test.js                                  6/6 pass
go test ./endpoint/agent/... -count=1                                                                ok
tofu apply (auth0 provider 1.63.0) on the dev tenant, then tofu plan                                 No changes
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

## State and follow-ups

- **Terraform state is local.** The terragrunt S3 backend does not exist yet, so the dev tenant was applied from a copy of the module with local state in the builder's session scratchpad. Before anyone else runs Terraform on this tenant, create the backend and `terragrunt import` the resources, or run `tofu state push` with that state file.
- The Auth0 account password and Terraform client secret are in the builder's session scratchpad only. Change the account password, and rotate the Terraform client secret, before the session ends.
- Test users `console-admin@example.com` (admin) and `no-tenant@example.com` (tenant, no role) exist in `agent-governance-users`. Delete them when they are no longer needed.
- Not done: prod tenant, `deploy/install.sh` passing the agent's M2M flags, turning local console passwords off, and the federation gateway on Auth0. All are listed in `docs/auth-migration.md`.
