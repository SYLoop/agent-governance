# Game-day

`deploy/gameday/run.sh` follows the runbooks in `docs/runbooks/`. It starts the control plane, dumps the database, kills the process, counts failed health probes, restarts with `docs/runbooks/restart-api.sh`, rolls back onto the binary saved before that start, and restores the dump.

```sh
PGPASSFILE=/tmp/governance.pgpass bash deploy/gameday/run.sh
```

The timeline is `evidence/timeline.json`.
