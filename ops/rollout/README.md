# Progressive delivery

`ops/rollout` promotes a release through a canary ring, then 25 percent of the endpoints still on the previous version, then the rest. Each ring is checked against a heartbeat window. A heartbeat outside that window rolls the ring back to the version it had before the ring and does not start the next ring.

The console page `GET /deployments` lists hostname, version, release, and since for the inventory loaded into that console process.

```sh
go run ./ops/rollout/cmd/demo -out ops/rollout/evidence
```

The demo uses eight in-process endpoint records. It does not install the live-agent harness.
