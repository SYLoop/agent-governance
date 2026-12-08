# Ephemeral control plane

`deploy/ephemeral/run.sh` builds the control plane, console, and gateway, starts them with Redis and NATS on localhost, probes that process set, and drops the database.

Docker Compose is not invoked. This machine has no Docker. The script reads the admin password from `PGPASSFILE` and the application-role fixture from `services/store/testdb.go`. Neither value is printed.

```sh
PGPASSFILE=/tmp/governance.pgpass bash deploy/ephemeral/run.sh
```

The measured run is `evidence/run.json`.
