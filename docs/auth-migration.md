# Auth migration log

## Starting point

- The control plane trusts the `X-Tenant-ID` header from callers. The product has no API keys.
- The console signs users in with local email and password accounts.
- So "migration from API keys" in the design means two moves: off header trust for API callers, and off local console passwords for people.
- Target: Auth0 issues RS256 access tokens. The API verifies them and takes the tenant and roles from the claims.
- Roles are the product roles in `contracts/rbac`: `admin`, `approver`, `viewer`, `auditor`. Machine clients use `service`. The design's earlier names (`admin`, `writer`, `reader`) are not used.
- Status: stage 1 (dual mode) runs against the dev tenant `dev-q7pl11xaw2kn55eo.us.auth0.com`. The endpoint agent has moved. The console signs in through Auth0, and local passwords still work.

## Stages

| Stage | What changes | Where it is set | Setting |
|---|---|---|---|
| 1. Dual mode | Bearer tokens are verified and fail closed. Calls with no token are still allowed and counted as `legacy_header`. | Control plane env | `AUTH_ISSUER`, `AUTH_AUDIENCE`, `AUTH_JWKS_URL`, `GOVERNANCE_AUTH_ALLOW_LEGACY=true` |
| 2. Move clients | One client at a time moves to an Auth0 M2M client. | `auth0_m2m_clients` in `deploy/terragrunt/live/dev/env.hcl` | Map key is the client name. `tenant_id` is the product tenant UUID. `roles = ["service"]`. |
| 3. Close legacy | Unset the legacy flag once the `legacy_header` count is zero. Header-only calls then get 401. | Control plane env | `GOVERNANCE_AUTH_ALLOW_LEGACY` unset |
| 4. Remove header path | Header code is removed. | Repo | Its own commit |

Notes:

- With `AUTH_ISSUER` unset, the control plane uses the header for every call and does not check bearer tokens.
- Stage 1 covers the control plane. The federation and console settings are in `auth/RUNBOOK.md`, Configuration.
- The metric has only a `method` label. It shows how many calls were legacy, not which client made them. Confirm per client from that client's own logs.

## Migration log

Status values: `not started`, `in progress`, `done`. A row is `done` only when its Evidence column points to the proof.

| Client | Old auth | New auth | Status | Date | Evidence |
|---|---|---|---|---|---|
| Endpoint agent (first) | `X-Tenant-ID` header | Auth0 M2M client `endpoint-agent` (`xkQ934OMKJIeu7u10D1JLQFNRjY3cIaU`), role `service`, product tenant `873f8246-704a-49ac-aaef-7609f4808dae` | done (dev) | 2026-12-09 | Agent run with `-token-url` against the dev control plane, 16:38:51Z to 16:39:11Z: `governance_api_auth_requests_total{method="jwt"}` 7 → 16, no `legacy_header` series. `endpoint/agent/runtime` sends no `X-Tenant-ID` when a token transport is set (`TestTransportReplacesLegacyHeaders`). Enrol `POST /v1/tenants/{id}/endpoints` → 201, audit actor `xkQ934OMKJIeu7u10D1JLQFNRjY3cIaU@clients`. See `auth/BUILD-REPORT.md`. |
| Console | Local email and password accounts | Auth0 Universal Login (regular web app) | in progress: Auth0 login works in dev, local passwords not yet turned off | 2026-12-09 | Universal Login user signed in as `admin`, audit `auth.login` with actor `auth0\|6b19823a5337196bc0bf052c`. See `auth/BUILD-REPORT.md`. |
| Federation gateway (edge and subgraphs) | Bearer JWT from the local dev issuer (`auth/cmd/devtoken`) | Same code, Auth0 values in `AUTH_ISSUER`, `AUTH_AUDIENCE`, `AUTH_JWKS_URL` | not started | TBD | none |

Completed moves: 1 (endpoint agent, dev).

## Remaining legacy users

These callers still use the header. They are allowed while stage 1 is on.

| User | Auth today | Next step | Date |
|---|---|---|---|
| Endpoint agent installs that are not started with `-token-url` | `X-Tenant-ID` header | Give each install its M2M flags; `deploy/install.sh` does not pass them yet | TBD |
| testrig live rig | `X-Tenant-ID` header | Not yet assigned a client | TBD |
| deploy/e2e scripts | `X-Tenant-ID` header | Not yet assigned a client | TBD |
| Federation governance subgraph to control plane | `X-Tenant-ID` header set from the verified caller's claims | Forward the caller's bearer token instead | TBD |

## How to log a move

1. Before the change, record `governance_api_auth_requests_total{method="legacy_header"}` and `governance_api_auth_requests_total{method="jwt"}`, with the time.
2. Make the change. Record the commit that adds the client to `auth0_m2m_clients` and the commit that switches the client to its bearer token.
3. After the client has made its normal calls, record both counter values again.
4. Record the evidence in the log row: the Auth0 client id (never the secret), the product tenant UUID, the date, and one successful call with a bearer token (route and HTTP status only, never the token).
5. Confirm the client no longer sends the header, from the client's own logs.
6. Set Status to `done` only when the client makes all its calls with bearer tokens.

For stage 3, record the date the legacy flag is unset and the `legacy_header` counter values from the period before it.

Never paste tokens, secrets, or live claims into this file.
