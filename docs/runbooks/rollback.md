# Rollback

Stop the current process and start the previous binary:

```sh
# Point STATE_DIR/bin/controlplane at the previous build, then:
bash docs/runbooks/restart-api.sh "$STATE_DIR"
curl -fsS --max-time 2 http://127.0.0.1:19080/healthz
```

The game-day did not keep a previous binary, so this rollback was not executed. The staged-rollout rollback is in the progressive-delivery pull request and was not re-run here.
