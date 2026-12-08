# DORA

`ops/dora` computes deployment frequency, lead time for changes, change failure rate, and MTTR. The definitions are in `docs/dora.md`.

```sh
go run ./ops/dora/cmd/dora -events ops/dora/evidence/events.json -out ops/dora/evidence/report.json
```

`GET /dora` renders a report loaded into the console process. The evidence file is merged pull requests 11–18. It is not the unmerged WP6 ledger.
