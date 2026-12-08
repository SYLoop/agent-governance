# TEST-REPORT — WP6 ephemeral environment

## Local

| Check | Result |
| --- | --- |
| `bash deploy/ephemeral/run.sh` | exit 0, evidence written |
| `go test -count=1 ./testrig/ -run TestEphemeralRunEvidence` | pass, 0.004s |
| Database gone after teardown | count 0 |

| `make fmt-check` | pass |
| `make test` | pass (testrig 4.255s) |
| `make lint` | pass, 0 issues, golangci-lint 2.15.0 |

## Not run

Docker Compose spin-up, install-e2e, e2e, live-rig, perf-smoke, user-journeys, secret-scan, supply-chain, GitGuardian, and iac were not run locally. A GitHub Actions workflow for this script was not added, so CI will not repeat the timing run.
