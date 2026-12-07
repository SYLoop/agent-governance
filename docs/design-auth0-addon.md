# Design — Auth0 Add-on for the Agent Governance Product

Status: DRAFT, 2026-12-07. Add-on to the agent-governance product (private repo `yansigit/agent-governance`). Builds on the control plane, console, and API that WP0/WP0.5 ship; it does not change them, it puts an identity layer in front of them.

Gate: starts only when an Auth0 tenant exists. The builder prepares everything up to that gate (code, configuration-as-code, runbook, migration plan); the tenant itself is created under the user's account, the same pattern as WP4-GCP's GCP-project gate and WP1b's AWS-login gate. No builder handles the user's Auth0 credentials.

## Goal

Make Auth0 the authentication and authorization layer for the governance product's console and API: users sign in through Auth0 Universal Login, the API accepts only Auth0-issued JWTs, and roles are enforced from token claims — replacing the product's current API-key roles with a real identity provider, and giving the candidate hands-on Auth0 experience on a real product surface.

## Gap coverage

| Theme | Job | Gap (JD wording, condensed) | Component that covers it |
|---|---|---|---|
| Auth0 (partial) | Pantheon 360198 | Auth0 experience; identity and access in a platform product | The whole add-on (§1–§4) |
| Enterprise security and compliance for multi-tenant SaaS (partial, supporting) | Omnissa 358657 | Multi-tenant isolation, RBAC, audit | §3 tenant claim + role model, §5 audit logging of auth events |
| AI-governance risks (partial, supporting) | Omnissa 358657 | Access control as a governance control | §3 allowlists: who can call the MCP/tool surface, enforced by token claims |

## Architecture

- **Tenant and applications (Auth0 free tier).** One Auth0 tenant (free tier; the design must not depend on any paid feature). Two application types: a Single Page Application for the console, and Machine-to-Machine applications for service clients (the endpoint agent, the Fleet Lab simulators, CI). One API defined in Auth0 (audience = the control-plane API identifier), RS256 signing, token lifetime short (15 minutes access, refresh via rotating refresh tokens for the SPA).
- **Universal Login, not embedded.** The console redirects to Auth0 Universal Login; no passwords are ever handled by the product's own code. Social connections are off by default; database connection (email + password) is the only connection, with brute-force protection and breached-password detection enabled (both free-tier features) and the settings recorded in-repo.
- **Roles and claims (the RBAC model).** Auth0 roles map onto the product's existing API-key roles from the Agentic Retrieval Platform pattern — `admin`, `writer`, `reader` — plus a `tenant` claim. A post-login Action enriches the access token with `tenant_id` and `roles` claims from the user's `app_metadata`; the control plane trusts only those claims. Authorization is enforced twice: the API gateway (or the control plane's auth middleware) validates the JWT signature, audience, and expiry; each handler checks the role claim against the endpoint's required role. The mapping table (endpoint → required role) lives in-repo and is tested.
- **Tenant model.** One Auth0 tenant serves all product tenants; the product's tenant is a claim, not an Auth0 tenant. A user belongs to exactly one product tenant (recorded in `app_metadata` at provisioning); cross-tenant access is impossible by construction because the claim is single-valued and the API filters every query by it. The design note records why this was chosen over one Auth0 tenant per product tenant (operational cost, free-tier limits, and the product's own tenant isolation already existing in the control plane).
- **Migration from API keys.** The control plane's existing API-key auth is not ripped out in one commit. Migration is staged: (1) Auth0 issued alongside API keys, both accepted, with a per-request auth-method metric so usage is visible; (2) service clients move to M2M tokens one by one, recorded in the migration log; (3) API keys are revoked per client, then the API-key path is removed and the removal is its own commit. The migration log (`docs/auth-migration.md`) is the evidence that the migration actually happened, not just that Auth0 was installed.
- **Auth events and audit.** Login, failed login, token refresh, and role-change events are exported from Auth0 (log stream to the product's own audit log where the free tier allows it; otherwise a scheduled export job) and correlated with the control plane's audit log by user id. This is the compliance evidence: who signed in, when, with which role, and what they did.
- **Local development.** A separate Auth0 dev tenant (free tier) for local runs; the dev tenant's configuration is the same Terraform/Auth0-provider code with different variables, so dev and prod cannot drift silently. No secrets in the repo: client secrets and the signing key reference live in SSM/vault, and the local compose setup documents exactly which values a developer must supply.

## Build order

1. Auth0 configuration as code (Terraform Auth0 provider): tenant settings, applications, API, roles, Action, branding — applied to the dev tenant first, reviewed, then to the prod tenant after the user creates it.
2. Control-plane auth middleware: JWT validation (JWKS, cached, with key rotation handling), role-claim checks, tenant filtering; unit tests with forged tokens (wrong audience, expired, wrong role) proving rejection.
3. Console login flow: redirect to Universal Login, token storage (in-memory + rotating refresh token, never localStorage), logout, session expiry handling.
4. M2M flow for the endpoint agent and one service client; the agent's migration is the first migration-log entry.
5. Audit export: auth events into the control-plane audit log, correlated by user id.
6. Migration: API-key clients moved one by one per the staged plan; API-key path removed in its own commit.
7. Runbook and the failure drills (Auth0 outage behavior: cached JWKS, fail-closed on validation errors — documented and tested).

## Deliverables

- `auth/` (or the control plane's auth package) — middleware, role map, tests.
- Terraform Auth0 configuration (dev + prod variables), applied to dev, prepared for prod.
- `docs/auth-migration.md` — the per-client migration log.
- `auth/RUNBOOK.md` — login failure, token expiry, Auth0 outage, role-change procedure, key rotation.
- BUILD-REPORT with the login-flow evidence and the migration log.

## Acceptance criteria (all must be evidenced)

- A real user signs in through Universal Login and reaches the console; the access token carries `tenant_id` and `roles` claims, shown in the evidence (claims listed, values redacted where sensitive — never paste a live token).
- The API rejects: a token with the wrong audience, an expired token, a token with a valid signature but the wrong role for the endpoint, and a request with no token. Each rejection is demonstrated by a test or a captured request, not asserted.
- One service client (endpoint agent or a simulator) authenticates with M2M tokens and calls the API successfully.
- The migration log records at least one client moved from API key to Auth0, and the API-key path is either removed or its remaining users are named with dates.
- Auth events (login, failed login) appear in the control-plane audit log correlated by user id.
- The Auth0-outage drill is run: with Auth0 unreachable, a request with a cached-JWKS-valid token succeeds and a request needing fresh JWKS fails closed; both outcomes are recorded.

## CV framing (draft, finalize only from measured results)

"Auth0 identity layer (side project, agent-governance product) — Auth0 Universal Login and RBAC for the console and API, JWT validation with tenant and role claims, machine-to-machine auth for agents, and a staged migration from API-key auth with audit-logged auth events."

Rules: no "POC" wording in any user-visible name or doc title inside the project; side-project labeling stays honest; the builder reports final results only, with the evidence above.

## What this deliberately does NOT cover

- Endpoint-agent authentication itself — agents keep their existing auth (passkey/mTLS as designed); Auth0 covers human users and M2M service clients, not the agent's hardware identity.
- Enterprise connections / SSO (Google Workspace, SAML, OIDC enterprise) — paid-tier features, out of scope; the design notes them as a future step, not a claim.
- Auth0 as the identity provider for any other product (Zephyr, the data platform) — this add-on is scoped to the governance product only.
- User provisioning workflows (invites, SCIM) beyond manual provisioning recorded in the runbook.
