# TEST-REPORT — WP6 game-day

## Local

| Check | Result |
| --- | --- |
| `bash deploy/gameday/run.sh` | exit 0 |
| Failed probes | 234 of 234 |
| Tenant rows after restore | 1 |
| `go test -count=1 ./testrig/ -run TestGameDayTimeline` | pass, 0.004s |
| Database gone after the run | count 0 |
| `make fmt-check` | pass |
| `make test` | pass (testrig 4.516s) |
| `make lint` | pass, 0 issues, golangci-lint 2.15.0 |

## Not run

Rollback, Docker Compose, a second site, install-e2e, e2e, live-rig, perf-smoke, user-journeys, secret-scan, supply-chain, GitGuardian, and iac were not run locally.
