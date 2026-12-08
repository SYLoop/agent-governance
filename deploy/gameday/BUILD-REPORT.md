# BUILD-REPORT — WP6 game-day

One run of `bash deploy/gameday/run.sh` on 2026-12-08. Figures are from `evidence/timeline.json`. The database `ephemeral_gameday` was absent afterwards (count 0).

| Event | Time |
| --- | --- |
| Process start | `2026-12-08T01:29:23.160526196Z` |
| First healthy | `2026-12-08T01:29:23.373265508Z` |
| Process killed | `2026-12-08T01:29:23.471520033Z` |
| Healthy again after `docs/runbooks/restart-api.sh` | `2026-12-08T01:29:24.686111034Z` |

Killed to recovered is 1.214591001 seconds. While the process was down, 234 probes ran and 234 failed. The probe loop is one second.

`pg_dump` took 0.064847092 seconds. Drop, create, and `pg_restore` took 0.165681566 seconds. After restore, `tenants` named `gameday` had 1 row.

The restart command is the incident runbook. The restore commands are the backup runbook. Neither command had to be corrected after this run.

## Not run

- Rollback. No previous binary was kept.
- Docker Compose deploy (`deploy/install.sh`). Docker is not installed.
- A second site, a DNS cutover, and RDS restore.
