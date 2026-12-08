# Rollback

Stop the current process and start the previous binary:

```sh
rm -f "$STATE_DIR/bin/controlplane"
cp "$STATE_DIR/bin/controlplane.prev" "$STATE_DIR/bin/controlplane"
bash docs/runbooks/restart-api.sh "$STATE_DIR"
curl -fsS --max-time 2 http://127.0.0.1:19080/healthz
```

`cp` onto the running file fails with "Text file busy". Removing the path first leaves the running process on the old inode and lets the previous binary take the name.

The game-day saves `bin/controlplane.prev` immediately after `go build`, before the process starts. That file is a copy of the same build. No older release artifact was on disk. The rollback copies it back onto `bin/controlplane` and runs the command above. The measured time and the health status are in `deploy/gameday/BUILD-REPORT.md`. Because the sha256 values match, that run proves the rollback mechanics. It is not a version rollback.
