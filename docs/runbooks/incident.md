# Incident: control plane not answering

This runbook was used by the game-day. The command that restarted the process is the one below.

## Detect

```sh
curl -fsS --max-time 2 http://127.0.0.1:19080/healthz
```

A non-zero exit means this process is not healthy.

## Restart

The state directory holds the binary and an env file created for that process. The env file is mode 0600 and is not printed.

```sh
bash docs/runbooks/restart-api.sh "$STATE_DIR"
```

## Confirm

```sh
curl -fsS --max-time 2 http://127.0.0.1:19080/healthz
```

The game-day record is `deploy/gameday/evidence/timeline.json`.
