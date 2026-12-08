# BUILD-REPORT — WP6 ephemeral environment

One run of `bash deploy/ephemeral/run.sh` on 2026-12-08. Numbers are from `evidence/run.json`. The database `ephemeral_wp6` was absent after teardown (`SELECT count(*) FROM pg_database WHERE datname = 'ephemeral_wp6'` returned 0).

| Measurement | Value |
| --- | --- |
| Go build of api, console, and gateway | 2.480193635 seconds |
| Spin-up until api, console, and gateway were healthy | 1.538589809 seconds |
| Teardown (stop processes and drop the database) | 0.043064743 seconds |
| `GET /healthz` on 127.0.0.1:18080 | 200 |
| `GET /login` on 127.0.0.1:18088 | 200 |
| Gateway healthcheck | ok |
| Redis `PING` on 127.0.0.1:16379 | PONG |
| NATS 2.12.15 `GET /healthz` on 127.0.0.1:18222 | 200 |
| Rows in `tenants` named `ephemeral` | 1 |

The build time is a warm Go cache. The probes talked to those ports. NATS was downloaded from the v2.12.15 GitHub release during the run.

## Not run

- `deploy/install.sh` and Docker Compose were not run. `docker` is not installed.
- No pull request was tested only inside this environment. GitHub Actions was not asked to run the script. The design's "one PR tested only in its ephemeral environment" is unmet.
- Helm and the otel collector were not started.
