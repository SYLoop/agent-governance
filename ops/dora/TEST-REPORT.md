# TEST-REPORT — WP6 DORA

## Local

| Check | Result |
| --- | --- |
| `go test -count=1 ./ops/dora/` | pass, 0.002s |
| `go test -count=1 ./console/` | pass, 0.386s |
| `TestFormulas` | 2 deployments, lead time 5400s, change failure rate 0.5, MTTR 1800s |
| `TestProductHistoryReport` | 11 deployments, change failure rate 0, MTTR not computed, report file matches |
| `TestDORAPageShowsReport` | HTTP 200, fixture values rendered, MTTR text "not computed" |
| `make fmt-check` | pass |
| `make test` | pass |
| `make lint` | pass, 0 issues, golangci-lint 2.15.0 |

The 5400s and 1800s figures are the formula fixture in `TestFormulas`, not the product history.

## Not run

Integration, install-e2e, e2e, live-rig, perf-smoke, user-journeys, secret-scan, supply-chain, GitGuardian, and iac were not run locally.
