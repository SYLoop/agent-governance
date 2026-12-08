# BUILD-REPORT — WP6 progressive delivery

Recorded 2026-12-08 from `go run ./ops/rollout/cmd/demo -out ops/rollout/evidence` on this VM. The timeline is `evidence/timeline.json`.

## What ran

Eight endpoint records, health window 30s, rings canary (one id), 25 percent, then 100 percent. Target release `6b.1` version `1.1.0`. Previous release `6b.0` version `1.0.0`.

The demo process window is `2026-12-08T01:19:35.013504671Z` to `2026-12-08T01:19:35.013571068Z` (66.397 microseconds).

Failure run, induced by clearing the canary heartbeat after deploy and before the health check:

- Deploy canary `00000000-0000-4000-8000-000000000001` at `2026-12-08T01:19:35.013551046Z`.
- Rollback the same endpoint at `2026-12-08T01:19:35.013551679Z` (633 nanoseconds later).
- `promoted=false`, `rolled_back=true`, `failed_ring=canary`.
- Inventory after rollback: all eight hostnames `rig-01` through `rig-08` remain version `1.0.0` release `6b.0`. The 25 and 100 rings did not deploy.

Healthy run, same fleet, heartbeats inside the window:

- Canary: 1 endpoint. Ring 25: 2 endpoints (`rig-02`, `rig-03`). Ring 100: 5 endpoints (`rig-04` through `rig-08`).
- Six events (deploy and healthy for each ring). `promoted=true`, `rolled_back=false`.
- Inventory after promotion: all eight on version `1.1.0` release `6b.1`.

`go test -count=1 ./ops/rollout/ ./console/` passed. `TestDeploymentsPageShowsInventory` got HTTP 200 for `GET /deployments` and the page contained `rig-01`, `1.0.0`, `6b.0`, and `2026-12-08T01:30:00Z`.

## Not run

- The live-agent harness install was not run. Heartbeats are fields on the endpoint records, not reports from a harness process.
- No AWS deploy, no traffic shift on a load balancer, no production fleet.
- `make fmt-check`, `make test`, and `make lint` passed locally. CI has not been recorded here.
