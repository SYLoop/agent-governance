# Upgrade

Rebuild the control plane and restart it with the incident command:

```sh
go build -o "$STATE_DIR/bin/controlplane" ./services/api/cmd/controlplane
bash docs/runbooks/restart-api.sh "$STATE_DIR"
curl -fsS --max-time 2 http://127.0.0.1:19080/healthz
```

The game-day's first start is this upgrade onto a freshly built binary. A schema migration beyond `store.Migrate` at process start was not run as a separate step.
