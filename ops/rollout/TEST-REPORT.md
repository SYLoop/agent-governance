# TEST-REPORT — WP6 progressive delivery

## Local

| Check | Result |
| --- | --- |
| `go test -count=1 ./ops/rollout/` | pass, 0.001s |
| `go test -count=1 ./console/` | pass, 0.375s |
| `TestCanaryFailureRollsBackAndStops` | canary rollback, later rings not deployed, inventory stays on 1.0.0 |
| `TestHealthyRingsWiden` | ring sizes 1, 2, 5 |
| `TestStaleHeartbeatBeforeDeployDoesNotPromote` | heartbeat older than 30s rolls back |
| `TestCommittedTimeline` | committed failure and healthy timelines match the demo |
| `TestDeploymentsPageShowsInventory` | HTTP 200, rows rendered |

| `make fmt-check` | pass |
| `make test` | pass (ops/rollout 0.002s, console 0.405s, testrig 4.313s; other modules cached or no tests) |
| `make lint` | pass, 0 issues in every module, golangci-lint 2.15.0 |

## Not run

Integration, install-e2e, e2e, live-rig, perf-smoke, user-journeys, secret-scan, supply-chain, GitGuardian, and iac were not run locally. CI runs them on the pull request. The live-agent rig was not started; the rollout used in-process endpoint records.
