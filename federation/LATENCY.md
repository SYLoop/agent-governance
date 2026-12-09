# Latency: one federated query vs the equivalent REST calls

Question: "for each endpoint in my tenant, its hostname, version, harness families, and 30-day spend."

| Path | Calls |
|---|---|
| Federated | 1 POST to the edge → JWT check → Router → governance subgraph (`endpoints`, then `harnesses` per endpoint, each a control-plane call with a JWT check) → spend subgraph (`_entities`, one rollup call per endpoint, JWT check). |
| REST, sequential | `GET /v1/tenants/{t}/endpoints`, `GET .../endpoints/{id}/harnesses` per endpoint, `GET /v1/rollups` on the spend service. No auth on this path (the services trust `X-Tenant-ID`). |

Measured with `federation/cmd/latency` from `federation/e2e/run.sh`: 10 warmups, then 200 samples per path, one endpoint seeded, everything on loopback. Raw output: [`evidence/latency.json`](evidence/latency.json).

Run 2026-12-09, 4 vCPU Intel Xeon @ 2.30GHz container, Postgres 16 local:

| Path | p50 ms | p95 ms | mean ms |
|---|---|---|---|
| Federated (edge + Router + 2 subgraphs) | 3.35 | 3.96 | 3.42 |
| REST, 3 sequential calls | 1.32 | 1.52 | 1.34 |

Reading: on loopback the gateway costs about 2 ms per query. That is the extra hops (edge, Router, subgraph) and three RS256 verifications (edge plus each subgraph). The REST path is faster here because round trips are nearly free on loopback and it skips auth. The federated path wins for a remote client when round-trip time exceeds ~1 ms per call, since it is one round trip instead of 2+N. That crossover is an inference, not a measurement; no remote-client run was made. The CI run prints the same JSON in the `integration-tests` log.
