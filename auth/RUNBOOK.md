# Auth runbook

Scope: the control plane, the console, and the federation edge. Auth0 is the identity provider. Terraform for Auth0 is in `deploy/terragrunt/`. Migration status is in `docs/auth-migration.md`.

## Configuration

| Variable | Process | Value | Notes |
|---|---|---|---|
| `AUTH_ISSUER` | Control plane; federation edge and subgraphs | `https://<auth0_domain>/` | Must equal the token `iss` exactly, trailing slash included. Setting it turns bearer auth on. |
| `AUTH_AUDIENCE` | Control plane; federation edge and subgraphs | `api_identifier` output | Must equal the token `aud`. |
| `AUTH_JWKS_URL` | Control plane; federation; console | `https://<auth0_domain>/.well-known/jwks.json` | Also accepts `http://` or `file://`. |
| `GOVERNANCE_AUTH_ALLOW_LEGACY` | Control plane | `true` during stage 1 only | Only the exact value `true` allows header-only calls. Unset it for stage 3. |
| `CONSOLE_OIDC_ISSUER` | Console | `https://<auth0_domain>/` | Same value as `AUTH_ISSUER`. Setting issuer, client id and redirect URL turns the "Sign in with your organization" button on. |
| `CONSOLE_OIDC_CLIENT_ID` | Console | `console_client_id` output | |
| `CONSOLE_OIDC_CLIENT_SECRET` | Console | From the console client in Auth0 | Never committed. Sent only to `/oauth/token`. |
| `CONSOLE_OIDC_REDIRECT_URL` | Console | `<console_base_url>/auth/callback` | Must be an allowed callback on the console client. |
| `CONSOLE_OIDC_AUDIENCE` | Console | `api_identifier` output | Same value as `AUTH_AUDIENCE`. The console verifies the access token against it. |
| `-token-url`, `-client-id`, `-audience` flags; `AGENT_CLIENT_SECRET` env | Endpoint agent | `https://<auth0_domain>/oauth/token`, the agent's `m2m_client_ids` entry, `api_identifier` | With `-token-url` the agent gets client-credentials tokens and stops sending `X-Tenant-ID` and `X-Actor`. The secret is env only, never a flag. |
| `AUTH0_CLIENT_ID`, `AUTH0_CLIENT_SECRET` | Terraform only, from the shell | Management API client | Never committed. Used only for `terragrunt` runs. |

The console reads these in `console/cmd/console/main.go` (`oidcSettings`). Local password sign-in keeps working while OIDC is on, until the console row in `docs/auth-migration.md` is done.

## Provisioning a user

Signup is disabled. An admin creates every user.

1. In the Auth0 dashboard, create the user in the `agent-governance-users` database connection.
2. Set `app_metadata` to `{"tenant_id": "<product tenant UUID>"}`. Without it, sign-in is denied.
3. Assign one product role: `admin`, `approver`, `viewer`, or `auditor`. Do not assign `service`. It is for machine clients only.
4. Ask the user to sign in at the console. Check that the console shows the expected role.

If a user has more than one role, the console uses the most privileged one.

Tokens carry `tenant_id` and `https://agent-governance/roles`. Auth0 silently drops a custom claim named plain `roles`, so the roles claim is namespaced.

To create users with the Management API instead of the dashboard, the calling client must be enabled on `agent-governance-users`. The module does not enable the Terraform client. Enable it, create the user, then disable it again; `terragrunt plan` shows no drift afterwards.

## Login failure

| Symptom | Cause | Fix |
|---|---|---|
| Auth0 shows "This account has no product tenant. Ask an admin to provision it." | `app_metadata.tenant_id` is missing or empty. The post-login Action denies the login. | Set `app_metadata.tenant_id`. The user signs in again. |
| Console shows "Your account has no console role. Ask an admin." (403) | The token has a tenant but no role the console accepts. The denial is audited as `auth.login_denied`. | Assign one product role in Auth0. |
| Console shows "The sign-in link expired. Start again." (400) | The state is unknown, already used, or older than 10 minutes. Pending logins live in process memory, so a console restart or a callback that reaches another replica also causes this. | Start again at `/auth/login`. If it repeats, check that one replica serves the whole flow. |
| Console shows "The identity provider returned a token this console does not accept." (401) | Verification failed: wrong audience, wrong issuer, wrong JWKS URL, or the key is not in the JWKS. Logged as "oidc access token rejected". | Compare `CONSOLE_OIDC_AUDIENCE`, the issuer, and `AUTH_JWKS_URL` with the Terraform outputs. |
| Console shows "The identity provider did not return a token." (502) | The code exchange failed: wrong client secret or redirect URL, or Auth0 is unreachable. Logged as "oidc token exchange". | Check `CONSOLE_OIDC_CLIENT_SECRET` and `CONSOLE_OIDC_REDIRECT_URL`. Check that Auth0 responds. |
| Console shows "The identity provider refused the sign-in." (401) | Auth0 returned an error to the callback, for example the no-tenant deny. Logged as "oidc login failed at the provider". | Read the log line. The usual cause is the missing tenant. |
| API returns 401 `invalid token` | Token expired, wrong audience or issuer, an unknown key during an outage, or clock skew beyond 30 seconds. | Get a new token. Check `AUTH_AUDIENCE` and `AUTH_ISSUER`. |
| API returns 401 `bearer token required` | Legacy mode is off and the caller sent no token. | The caller must move to a bearer token. See the migration log. |
| API returns 403 `token has no tenant` | The token has no `tenant_id` claim. | Check the Action and the user's `app_metadata`, or the client's metadata. |
| API returns 403 `requires one of roles` | The token lacks a role the route needs (see `routeRoles` in `services/api/authz.go`). | Change the role (see Role change procedure). |
| API returns 403 `tenant denied` | The `tenant_id` query parameter differs from the token's tenant. | Send the token's own tenant, or use a token for that tenant. |

## Token expiry

- Access tokens last 15 minutes (900 seconds). The module accepts 300 to 3600 seconds.
- The verifier allows 30 seconds of clock skew.
- Machine clients get a new token with the client credentials grant before the old one expires, or after a 401.
- The console does not keep the Auth0 token. The callback reads the access token, then issues a server-side console session. The console asks for no `offline_access` scope, so Auth0 issues no refresh token. Token expiry does not end a console session. The console session's own lifetime is set in the console code.
- Auth0's own login session lasts 24 hours, or 8 hours idle (tenant settings in Terraform). After that, the user signs in again at Universal Login.

## Auth0 outage behavior

- The verifier fetches the JWKS on first use and caches it.
- An unknown key id triggers a refetch. At most one refetch happens per `RefreshEvery` (default 1 minute).
- A failed refetch keeps the cache.
- During an outage, a token signed by a cached key still verifies. A token that needs a key not in the cache fails closed with 401.
- If the process has never fetched the keys, every token fails until Auth0 is reachable.
- Console login cannot finish during an outage. The console does not call Auth0 after login, so existing console sessions keep working.

Tests:

- `TestKeyRotationAndOutage` in `auth/jwt_test.go` covers a rotated key, a cached-key token during an outage, and a new-key token failing closed.
- `TestBearerAuthEndToEnd` in `services/api/auth_integration_test.go` runs the same drill through the API. It needs the `integration` build tag and Postgres.

## Role change procedure

1. In Auth0, change the user's role assignment. Keep exactly one product role.
2. The post-login Action reads roles at login. A new token carries the new role. A token already held keeps the old role until it expires, at most 15 minutes after the change.
3. The console session holds one role from its login. The user signs out and signs in again to pick up the change.
4. Check the result. For the console, sign in and check the role shown. For the API, a call that needs the new role succeeds with a new token.

## Key rotation

1. Rotate the tenant's signing key in the Auth0 dashboard. New tokens are signed with the new key.
2. No product change is needed. Auth0 publishes the next key before it is used, so a rotation usually signs with a key already in the cached JWKS. The verifier sees the new key id on the first token that uses it and refetches the JWKS once.
3. The refetch is rate limited to one per `RefreshEvery` (default 1 minute). A token with the new key id can get 401 `invalid token` until that window passes. The client retries and succeeds.
4. Keep the previous key published for at least 15 minutes after new tokens start. Tokens signed with it expire within the 15-minute access token lifetime. Then remove the previous key in Auth0.

## Applying the Terraform

Prerequisites:

1. The user creates the Auth0 dev tenant under the user's account.
2. The user creates a Management API machine-to-machine app in that tenant, with the rights the module needs.
3. Export `AUTH0_CLIENT_ID` and `AUTH0_CLIENT_SECRET` in the shell only. Never commit them or put them in `env.hcl`.
4. In `deploy/terragrunt/live/dev/env.hcl`, replace the placeholders with real values:
   - `auth0_domain`: the tenant domain.
   - `auth0_api_identifier`: the API audience. Any `https://` identifier works.
   - `console_base_url`: the console origin, with no path. Use `http://localhost:<port>` for dev.

Run:

```
cd deploy/terragrunt/live/dev/auth0
terragrunt plan
terragrunt apply
```

Before applying, read the plan. The module manages the tenant itself (`auth0_tenant`), so check any change to the tenant's name or session settings on a tenant that already exists.

On a tenant created before this module, Auth0 has already enabled the default `Username-Password-Authentication` database (open sign-up) and `google-oauth2` on every existing client. The module stops this for new clients (`enable_client_connections = false`) and points Universal Login at `agent-governance-users` (`default_directory`). It does not manage the default connections, so remove the console and M2M clients from them once, with the Management API: `PATCH /api/v2/connections/{id}/clients` with `[{"client_id": "<id>", "status": false}]`. Without this, Universal Login answers "Wrong email or password" or "Invalid connection" for real users.

The credentials-exchange Action runs for every client-credentials token in the tenant, including Terraform's own Management API token. It only acts when the audience is the product API (Action secret `API_IDENTIFIER`). Before that check, it denied Terraform's token and locked Terraform out.

After the apply, copy the outputs into the Configuration table: `api_identifier`, `console_client_id`, and `m2m_client_ids`. Client secrets stay in Auth0 and the secret store.
