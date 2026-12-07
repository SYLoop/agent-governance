# Design — GraphQL Federation Gateway (Apollo Router)

Status: DRAFT, 2026-12-07. Add-on to the agent-governance product (private repo `yansigit/agent-governance`) and the Agentic Retrieval Platform. It adds a federated GraphQL layer in front of existing APIs; it does not replace any REST API, and no existing service is rewritten to be a subgraph — subgraphs are thin adapters over the services that already exist.

## Goal

Put one Apollo-style federated GraphQL gateway in front of the governance product's control-plane API and the retrieval platform's query API, so a client can ask one question that spans both systems (an agent endpoint, its releases, and the documents that describe it) and get one answer. The experience being built is GraphQL federation itself: subgraph design, supergraph composition in CI, and gateway auth — not "a GraphQL API".

## Gap coverage

| Theme | Job | Gap (JD wording, condensed) | Component that covers it |
|---|---|---|---|
| GraphQL gateway / federation (partial) | Pantheon 360198 | GraphQL gateway and federation experience | The whole add-on (§1–§4) |
| Distributed systems fundamentals (partial, supporting) | Grafana Labs 369639 | Query planning across services, entity resolution | §2 entity resolution across subgraphs |
| Enterprise security and compliance (partial, supporting) | Omnissa 358657 | Authorization at the gateway | §3 Auth0 JWT passthrough + per-subgraph auth |

## Architecture

- **Gateway choice: Apollo Router (Rust, open-source).** The Router is the current open-source reference implementation for Federation 2; it is a compiled binary with no Node runtime in production, which fits the estate's containerized deployment. Apollo Server as a gateway is the documented alternative and is rejected here with the reason recorded (the Router is the maintained path; a JS gateway would add a second runtime for the same job). Apollo Studio cloud is not used — composition and the schema registry are self-hosted in the repo (see below).
- **Subgraphs (three, thin adapters).**
  1. **Governance subgraph** — over the control-plane API: `AgentEndpoint` (id, version, fleet, status), `Release` (version, rollout ring, status), `Fleet` (name, desired version). The subgraph is a small Go service that translates GraphQL field resolvers into the control plane's existing REST/gRPC calls; it owns no data of its own.
  2. **Retrieval subgraph** — over the Agentic Retrieval Platform: `Document` (id, title, chunk, score) and a `search` query. Same pattern: a thin adapter over the existing retrieval API.
  3. **Data-platform subgraph** — over the Real-Time Data Platform's read API: `Mart` (name, row count, freshness) and one mart query (daily revenue + risk flags). Included because the cross-system question is more convincing with three systems, and because the read API already exists; if the read API is not yet built, this subgraph is phase 2 and the design says so explicitly instead of pretending otherwise.
- **Federation mechanics.** Each subgraph publishes a Federation 2 schema with `@key` on its entities (`AgentEndpoint @key(fields: "id")`, `Document @key(fields: "id")`) and `@external`/`@requires` where one subgraph needs another's fields. The cross-subgraph link is the deliberate design point: `AgentEndpoint.documents` resolves via the retrieval subgraph using the endpoint's id, and `Release.endpoints` resolves via the governance subgraph. Supergraph composition runs in CI with Rover CLI (`rover supergraph compose` from the three subgraph schemas), the composed supergraph is committed as an artifact, and the Router loads it at startup — composition is never done by hand on a laptop.
- **Auth: Auth0 JWT passthrough.** The gateway validates the Auth0 JWT (same audience and JWKS as the Auth0 add-on design) and forwards the token to subgraphs; each subgraph re-validates it and enforces its own role checks. The gateway never invents its own auth model and never strips auth on the way through — a request that fails auth at the gateway fails everywhere, and a request that passes the gateway but fails a subgraph's role check fails with that subgraph's error, which the acceptance tests demonstrate.
- **Query planning and safety.** The Router's default query planning is used; the design adds: query depth and complexity limits in the Router config, persisted queries as a phase-2 option (documented, not built), and a latency note comparing one federated query against the equivalent three REST calls (measured, not claimed).
- **Deployment.** Containerized Router + three small subgraph services; GitHub Actions build → GHCR → Argo CD to the k3s target, same pattern as the other platforms. The Router config (supergraph artifact reference, auth config, limits) is in-repo; no Apollo cloud account is needed.

## Build order

1. Subgraph schemas first, written as `.graphql` files and reviewed before any code — the schema is the contract, and the three schemas must agree on entity keys.
2. Governance subgraph (Go, thin adapter) + its tests; one entity resolvable.
3. Retrieval subgraph + the cross-subgraph field (`AgentEndpoint.documents`); one federated query working end to end.
4. Rover composition in CI; the composed supergraph committed as an artifact; the Router loading it.
5. Auth0 JWT validation at the gateway + per-subgraph role checks; the auth rejection tests.
6. Data-platform subgraph (phase 2 if the read API is not ready — do not fake the read API to hit a date).
7. Latency note (federated query vs. three REST calls) and the runbook.

## Deliverables

- `federation/` — Router config, subgraph schemas, the three subgraph services, Rover composition config and CI job.
- `federation/RUNBOOK.md` — schema change procedure (how a subgraph schema change flows through composition to the gateway), auth failure, subgraph outage behavior (partial data vs. hard failure — pick one per field and document it).
- `federation/LATENCY.md` — the measured comparison note.
- BUILD-REPORT with the cross-subgraph query evidence.

## Acceptance criteria (all must be evidenced)

- One federated query returns data from at least two subgraphs in a single response (e.g., an endpoint with its releases and its documents), captured as a real response, not a mocked one.
- Supergraph composition runs in CI and fails the build on a schema conflict (demonstrated by one intentionally conflicting change, then reverted).
- Auth: a request with no token is rejected at the gateway; a request with a valid token but the wrong role for a subgraph field is rejected by that subgraph; both rejections are captured.
- A subgraph outage is demonstrated: with the retrieval subgraph down, the federated query returns the governance data with a documented partial-data or error behavior (whichever the design chose, the behavior matches the runbook).
- The latency note reports measured numbers for the federated query and the equivalent REST calls.

## CV framing (draft, finalize only from measured results)

"GraphQL federation gateway (side project, agent-governance product) — Apollo Router federating the governance, retrieval, and data-platform APIs into one supergraph, with schema composition in CI and Auth0 JWT auth enforced at the gateway and per subgraph."

Rules: no "POC" wording in any user-visible name or doc title inside the project; side-project labeling stays honest; the builder reports final results only, with the evidence above.

## What this deliberately does NOT cover

- Replacing any REST API — the REST APIs stay the system of record; the gateway is a read-oriented aggregation layer.
- Subscriptions — real-time GraphQL subscriptions are phase 2; this design covers queries (and mutations only where a subgraph already has the mutation).
- Apollo Studio cloud, managed schema registry, or any paid Apollo feature — composition is local, in CI, with Rover.
- A new data model — subgraphs adapt existing APIs; no service is rewritten to fit GraphQL.
