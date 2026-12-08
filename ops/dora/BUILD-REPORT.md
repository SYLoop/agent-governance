# BUILD-REPORT — WP6 DORA

Computed 2026-12-08 by `go run ./ops/dora/cmd/dora -events ops/dora/evidence/events.json -out ops/dora/evidence/report.json`.

Source: GitHub pull requests 11–18 on this repository, queried the same day. `recorded_at` is `mergedAt`. Lead time uses the first commit `authoredDate` on that pull request. Gate results are the GitHub check-runs on the merge commit. The failure and incident arrays are empty.

## Measured

| Metric | Value |
| --- | --- |
| Deployments | 8 |
| Window | `2026-12-07T05:39:10Z` to `2026-12-08T00:56:16Z` (69426 seconds) |
| Deploys per day | 9.955924293492352 |
| Lead time mean | 13428.375 seconds |
| Change failure rate | 0 (0 failed releases / 8) |
| Incidents | 0 |
| MTTR | not computed |

Lead time per release, in seconds: pr-11 2135, pr-12 37307, pr-13 42854, pr-14 12116, pr-15 1193, pr-16 1837, pr-17 2660, pr-18 7325.

Deployments by UTC day: 2026-12-07 has 7, 2026-12-08 has 1.

pr-11's `github-check-runs` gate is `failure` because `image-push` concluded failure (9 other check runs success, 10 total). That gate failure is not a change failure. No rollback or kill event was in the stream.

## Not run

- MTTR was not computed. No incident open/resolve events were available. `mttr_seconds` is 0 only because the field is numeric; `mttr_computed` is false.
- WP6 release rows are not in this file. Those pull requests are not merged, so they are not part of main's history.
- No production deploy clock other than merge to main was available.
