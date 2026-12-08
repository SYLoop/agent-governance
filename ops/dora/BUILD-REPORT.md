# BUILD-REPORT — WP6 DORA

Computed 2026-12-08 by `go run ./ops/dora/cmd/dora -events ops/dora/evidence/events.json -out ops/dora/evidence/report.json`.

Source: GitHub pull requests 11–21 on this repository, queried the same day. Pull requests 19, 20, and 21 were added after they merged to main. `recorded_at` is `mergedAt`. Lead time uses the earliest commit `authoredDate` on that pull request. Gate results are the GitHub check-runs on the merge commit. The failure and incident arrays are empty.

## Measured

| Metric | Value |
| --- | --- |
| Deployments | 11 |
| Window | `2026-12-07T05:39:10Z` to `2026-12-08T01:57:11Z` (73081 seconds) |
| Deploys per day | 13.004748156155499 |
| Lead time mean | 10242.363636363636 seconds |
| Change failure rate | 0 (0 failed releases / 11) |
| Incidents | 0 |
| MTTR | not computed |

Lead time per release, in seconds: pr-11 2135, pr-12 37307, pr-13 42854, pr-14 12116, pr-15 1193, pr-16 1837, pr-17 2660, pr-18 7325, pr-19 1282, pr-20 1742, pr-21 2215.

Deployments by UTC day: 2026-12-07 has 7, 2026-12-08 has 4.

Check runs on the new merge commits:

- pr-19 `63927f8147461588a829bdc7e56c0a12987f1334`: 16 check runs, all success.
- pr-20 `8500980502753249c345c13fba789635bde8a50e`: 186 check runs, 30 success, 156 skipped, 0 failure. The skipped runs are the extra records from calling one reusable workflow once per gate. The gate result is success.
- pr-21 `0ce0f97a0efe92f7b69d0ebcef4a8254bfe8c92f`: 17 check runs, all success.

pr-11's `github-check-runs` gate is `failure` because `image-push` concluded failure (9 other check runs success, 10 total). That gate failure is not a change failure. No rollback or kill event was in the stream.

## Not run

- MTTR was not computed. No incident open/resolve events were available. `mttr_seconds` is 0 only because the field is numeric; `mttr_computed` is false.
- Pull requests 22–24 merged after this report was written, so they are not in this file. Pull request 25 is not merged.
- The canary rollback in `ops/rollout/evidence/timeline.json` is a lab timeline. It is not a rollback or kill event for a release in this stream, and it was not counted.
- No production deploy clock other than merge to main was available.
