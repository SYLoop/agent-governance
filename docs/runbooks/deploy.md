# Deploy

The compose install is `bash deploy/install.sh`. It needs Docker Compose. It was not run in the game-day because Docker is not installed.

The process deploy used by the game-day is:

1. Create an empty database and the `governance_app` role.
2. `go build -o "$STATE_DIR/bin/controlplane" ./services/api/cmd/controlplane`
3. Write `$STATE_DIR/api.env` with `GOVERNANCE_ADMIN_DATABASE_URL`, `GOVERNANCE_APP_DATABASE_URL`, `GOVERNANCE_APP_ROLE`, and `GOVERNANCE_HTTP_ADDR=127.0.0.1:19080`.
4. `bash docs/runbooks/restart-api.sh "$STATE_DIR"`
5. `curl -fsS http://127.0.0.1:19080/healthz`

`deploy/gameday/run.sh` performs those steps and records the times.
