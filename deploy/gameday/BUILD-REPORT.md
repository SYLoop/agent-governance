# BUILD-REPORT — WP6 game-day

One run of `bash deploy/gameday/run.sh` on 2026-12-08, after the rollback path was added. Figures are from `evidence/timeline.json`. The database `ephemeral_gameday` was absent afterwards (count 0).

| Event | Time |
| --- | --- |
| Process start | `2026-12-08T02:23:12.864354446Z` |
| First healthy | `2026-12-08T02:23:13.076496123Z` |
| Process killed | `2026-12-08T02:23:13.168046498Z` |
| Healthy again after `docs/runbooks/restart-api.sh` | `2026-12-08T02:23:14.381398515Z` |
| Rollback started | `2026-12-08T02:23:14.382463826Z` |
| Rollback healthy | `2026-12-08T02:23:14.615501990Z` |

Killed to recovered is 1.213352017 seconds. While the process was down, 226 probes ran and 226 failed. The probe loop is one second.

`pg_dump` took 0.059590774 seconds. Drop, create, and `pg_restore` took 0.162091841 seconds. After restore, `tenants` named `gameday` had 1 row.

Rollback ran. `bin/controlplane.prev` is a copy of this run's `go build`, saved before the process started. No older release artifact was on disk. The script removed `bin/controlplane` and copied the saved file back, then ran `docs/runbooks/restart-api.sh`. `rollback_seconds` is 0.233077096. `healthz` returned 200. Both sha256 values are `74856fe753180bb9806cd58529795c3ba539978b2300690561d3747a2119c53a`. The two values are identical, so this run proves the rollback mechanics. It is not a version rollback.

An earlier attempt in the same session exited 1. `cp` onto the running binary printed `cp: cannot create regular file '.../bin/controlplane': Text file busy`. `docs/runbooks/rollback.md` now removes that path before the copy. The table above is the run after that change.

## Not run

- Docker Compose deploy (`deploy/install.sh`). Docker is not installed.
- A second site, a DNS cutover, and RDS restore.
