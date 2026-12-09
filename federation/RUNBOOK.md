# Federation gateway runbook

Processes, one pod or host:

| Process | Listens | Role |
|---|---|---|
| `federation edge` | `LISTEN_ADDR` (e2e: 4080) | Public entry. Validates the JWT (issuer, audience, expiry, RS256 against the JWKS), returns 401 otherwise, proxies to the Router. |
| Apollo Router v2.5.0 | 127.0.0.1:4000, health 127.0.0.1:8088 | Query planning over `supergraph.graphql`. Forwards `Authorization` to subgraphs. No GraphOS license. |
| `federation governance` | 127.0.0.1:4001 | Subgraph over the control-plane API. |
| `federation spend` | 127.0.0.1:4002 | Subgraph over the spend service. |
| `federation retrieval` | 127.0.0.1:4003 | Subgraph over the Agentic Retrieval Platform (`RETRIEVAL_URL`, `POST /query`). 30 s upstream timeout, because the platform generates and grades an answer per query. |
| `federation dataplatform` | 127.0.0.1:4004 | Subgraph over the Real-Time Data Platform read API (`DATA_PLATFORM_URL`, `GET /v1/daily-revenue`). `DATA_PLATFORM_API_KEY` is a `reader` key for that API (secret store, never committed). `DATA_PLATFORM_TENANT_ID` is the one product tenant allowed to read it. |

All Go processes read `AUTH_ISSUER`, `AUTH_AUDIENCE`, `AUTH_JWKS_URL`. With Auth0 these are `https://<tenant>.auth0.com/`, the API identifier, and `https://<tenant>.auth0.com/.well-known/jwks.json` (dev tenant values are in `auth/RUNBOOK.md`).

Why an edge in front of the Router: the Router's JWT plugin and operation depth limits need a GraphOS license, and the design rules out Apollo cloud. The edge does the gateway check with the same `auth` package the subgraphs use.

## Schema change procedure

1. Edit `schemas/<subgraph>.graphql`. Keep `@key(fields: "id")` on `AgentEndpoint` identical in every subgraph.
2. Regenerate the subgraph: `cd federation/<subgraph> && go run github.com/99designs/gqlgen generate`. Implement new resolvers in `<subgraph>.resolvers.go`; adapter code stays in `resolver.go`.
3. `bash federation/scripts/install-tools.sh && bash federation/scripts/compose.sh --write`, commit `supergraph.graphql`.
4. CI (`integration-tests` → `TestSupergraphComposes`) composes again and fails if the schemas conflict or the committed supergraph is stale. Composition is never done by hand outside this script.
5. Deploy subgraphs before the Router picks up the new supergraph when a field is added; Router first when a field is removed.

## Auth failures

| Symptom | Where | Meaning |
|---|---|---|
| HTTP 401 `UNAUTHENTICATED` from the edge | edge | No bearer token, bad signature, wrong `aud`/`iss`, expired, or unknown `kid` after a JWKS refetch. |
| HTTP 200, field `null`, error `code: FORBIDDEN`, `service: governance` | subgraph | Valid token without the role for that field (`auditEvents` needs `admin` or `auditor`), or no `tenant_id` claim. Other fields still resolve. |
| HTTP 200, `dailyRevenue: null`, `FORBIDDEN`, `service: dataplatform` | subgraph | Role is not `admin` or `auditor`, or the token's tenant is not `DATA_PLATFORM_TENANT_ID`. Revenue is company data, not per product tenant, so every other tenant is refused. |
| Subgraph returns 401 | subgraph | Request reached a subgraph without a valid token, i.e. it bypassed the edge. Subgraphs re-validate every request. |

Tenant isolation: the subgraphs send `X-Tenant-ID` from the token's `tenant_id` claim only. There is no tenant argument in the schema. The retrieval corpus is shared reference documentation and has no tenant; any product role may search it.

## Subgraph outage behavior (chosen per field)

| Field | On upstream outage |
|---|---|
| `AgentEndpoint.spend` (spend subgraph) | **Partial data.** The field is nullable. The response keeps all governance data, `spend` is `null`, and `errors[]` has `code: SUBREQUEST_HTTP_ERROR`, `service: spend` at the entity path (`endpoints.N`). |
| `AgentEndpoint.auditEvents` | **Partial data.** Nullable; `null` plus an error. |
| `AgentEndpoint.documents`, `Query.search` (retrieval subgraph) | **Partial data.** Both nullable; `null` plus `SUBREQUEST_HTTP_ERROR`, `service: retrieval`. Governance, spend and revenue data are kept. |
| `Query.dailyRevenue` (data-platform subgraph) | **Partial data.** Nullable; `null` plus an error. |
| `Query.endpoints`, `endpoint`, `harnesses` (governance) | **Hard failure.** The root data is unavailable; `data.endpoints` is `null` with an error. |

`federation/e2e/run.sh` stops the spend subgraph and asserts the partial-data shape, then restarts it and asserts full data again. With `RETRIEVAL_URL`, `DATA_PLATFORM_URL` and `DATA_PLATFORM_API_KEY` set, it does the same for the retrieval subgraph. Those upstreams live outside this repository, so CI skips that part.

## JWKS / identity provider outage

The verifier caches the JWKS. Tokens signed by a cached key keep working. A token with an unknown `kid` triggers at most one refetch per minute; if the provider is down that token fails closed (401). Tested in `auth/jwt_test.go` (`TestKeyRotationAndOutage`).

## Health

`GET /healthz` on the edge and every subgraph; `GET http://127.0.0.1:8088/health` on the Router.
