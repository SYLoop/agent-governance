# Auth migration log

## Starting point

- The control plane trusts the `X-Tenant-ID` header from callers. The product has no API keys.
- The console signs users in with local email and password accounts.
- So "migration from API keys" in the design means two moves: off header trust for API callers, and off local console passwords for people.
- Target: Auth0 issues RS256 access tokens. The API verifies them and takes the tenant and roles from the claims.
- Roles are the product roles in `contracts/rbac`: `admin`, `approver`, `viewer`, `auditor`. Machine clients use `service`. The design's earlier names (`admin`, `writer`, `reader`) are not used.
- Status: blocked. No Auth0 tenant exists. The user creates it. Until then no client has moved and no migration step has run.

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
| Endpoint agent (first) | `X-Tenant-ID` header | Auth0 M2M client, role `service` | not started, blocked on Auth0 tenant | TBD | none |
| Console | Local email and password accounts | Auth0 Universal Login (regular web app) | not started, blocked on Auth0 tenant | TBD | none |
| Federation gateway (edge and subgraphs) | Bearer JWT from the local dev issuer (`auth/cmd/devtoken`) | Same code, Auth0 values in `AUTH_ISSUER`, `AUTH_AUDIENCE`, `AUTH_JWKS_URL` | not started, blocked on Auth0 tenant | TBD | none |

Completed moves: 0.

## Remaining legacy users

These callers still use the header. They are allowed while stage 1 is on.

| User | Auth today | Next step | Date |
|---|---|---|---|
| Endpoint agent | `X-Tenant-ID` header | First migration (see the log above) | TBD after tenant exists |
| testrig live rig | `X-Tenant-ID` header | Not yet assigned a client | TBD after tenant exists |
| deploy/e2e scripts | `X-Tenant-ID` header | Not yet assigned a client | TBD after tenant exists |
| Federation governance subgraph to control plane | `X-Tenant-ID` header set from the verified caller's claims | Forward the caller's bearer token instead | TBD after tenant exists |

## How to log a move

1. Before the change, record `governance_api_auth_requests_total{method="legacy_header"}` and `governance_api_auth_requests_total{method="jwt"}`, with the time.
2. Make the change. Record the commit that adds the client to `auth0_m2m_clients` and the commit that switches the client to its bearer token.
3. After the client has made its normal calls, record both counter values again.
4. Record the evidence in the log row: the Auth0 client id (never the secret), the product tenant UUID, the date, and one successful call with a bearer token (route and HTTP status only, never the token).
5. Confirm the client no longer sends the header, from the client's own logs.
6. Set Status to `done` only when the client makes all its calls with bearer tokens.

For stage 3, record the date the legacy flag is unset and the `legacy_header` counter values from the period before it.

Never paste tokens, secrets, or live claims into this file.
