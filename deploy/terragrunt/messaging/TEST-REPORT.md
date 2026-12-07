# TEST-REPORT

Package: WP1c messaging
Date: 2026-12-07

## Commands

```sh
bash deploy/terragrunt/scripts/check.sh
cd services/messaging && go test -count=1 -timeout 120s -v -run 'TestSubject|TestNATS|TestSNS|TestSQS|TestLoad'
cd services/messaging && go test -race -count=1 -timeout 120s .
cd services/api && go test -count=1 -timeout 180s .
```

Go 1.27.4. NATS server library 2.12.15 (embedded). AWS SDK v2 clients are mocked by an in-process FIFO broker. No AWS credentials were loaded for these tests.

## Unit tests

`services/messaging`:

- Subject is `agent-governance.<kind>.<group>`, and an empty group uses the tenant. An empty id is rejected.
- Embedded NATS: publish and consume one kill event.
- Embedded NATS: a handler error is redelivered, and after `MaxDeliver` 2 the payload is on `AGENT_EVENTS_DLQ`.
- SNS fake: audit and alert go to different topics, `MessageGroupId` is the subject, `MessageDeduplicationId` is the event id, a duplicate id is dropped by the broker, and the consumer returns both events.
- SQS fake: three failed receives move the body to the dead-letter queue.

`services/api`:

- `emit` does nothing when `Events` is nil.
- `emit` records the event when publish returns an error, and the error does not panic.

`go test` in `services/api` (the package's non-integration tests) passed.

## Integration tests

No new test talks to PostgreSQL, LocalStack, or AWS. The API package's existing integration tests were not part of this run. They stay gated on `GOVERNANCE_TEST_DATABASE_URL` the way CI already runs them.

## End-to-end tests

Helm was templated and linted by `check.sh`. The chart was not installed. The control plane connects to a backend only when `GOVERNANCE_MESSAGING_BACKEND` is set, so the laptop install path is unchanged.

## Live tests

None. Live SNS/SQS apply and a live plan need an AWS login. This environment must not obtain credentials. `check.sh` prints `SKIP terragrunt run --all plan` for that reason.

## User-perspective tests

None added. The console and the operator journeys do not gain a new screen in this package.

## Performance

`TestLoadOrdering` publishes 2000 events across 8 groups (250 each), then one consumer reads them. Per-group publish is serial. Groups run together. The clock starts at the first publish and stops when the consumer has every event.

Run on this VM, 2026-12-07, after the server bump to 2.12.15, `go test -run TestLoadOrdering -v` in `services/messaging`:

```text
LOAD backend=nats-jetstream messages=2000 groups=8 elapsed=88.686331ms throughput_per_s=22551.4 ordering=per-subject-held live_aws=false
LOAD backend=sns-sqs-fifo-fake messages=2000 groups=8 elapsed=6.738667ms throughput_per_s=296794.6 ordering=per-group-held live_aws=false
```

Two earlier runs of the same test, on embedded NATS 2.11.10:

```text
LOAD backend=nats-jetstream messages=2000 groups=8 elapsed=108.449164ms throughput_per_s=18441.8 ordering=per-subject-held live_aws=false
LOAD backend=sns-sqs-fifo-fake messages=2000 groups=8 elapsed=10.012536ms throughput_per_s=199749.6 ordering=per-group-held live_aws=false
```

```text
LOAD backend=nats-jetstream messages=2000 groups=8 elapsed=89.360974ms throughput_per_s=22381.1 ordering=per-subject-held live_aws=false
LOAD backend=sns-sqs-fifo-fake messages=2000 groups=8 elapsed=7.246216ms throughput_per_s=276006.1 ordering=per-group-held live_aws=false
```

Ordering held in each run: within each subject (NATS) and within each message group (FIFO fake), the consumer saw the ids in publish order.

The NATS number is an embedded server in this process, file storage, one consumer. The SNS/SQS number is the in-process fake. It has no network and no AWS. It is evidence that the publisher sets the FIFO group id and the consumer preserves that order. It is not a live SQS measurement. The runs differ by several thousand messages per second, so none of these figures is a capacity target. The test fails if order breaks or if throughput is not positive. It does not enforce a high floor.

## Failures and negatives

- No live AWS test, and none is claimed.
- LocalStack was not started.
- The Helm `nats` CLI Job was not executed. The JSON it renders was created successfully on embedded NATS 2.12.15 (`accepted AGENT_EVENTS control-plane AGENT_EVENTS_DLQ`).
- `go test -race` on `services/messaging` passed (about 1.8s of test time plus the race build).
- golangci-lint 2.15.0: 0 issues on `services/messaging` and `services/api`.
- `bash deploy/terragrunt/scripts/check.sh` exited 0. Messaging module tests 2 passed. Trivy reported 0 misconfigurations at HIGH and CRITICAL.
- `bash scripts/supply-chain.sh` exited 0 on this tree. Grype 0.122.1 printed `No vulnerabilities found`. The nine high advisories were on nats-server v2.11.10. This tree uses v2.12.15. govulncheck v1.10.0 printed `No vulnerabilities found` for every workspace module. npm audit reported 0 vulnerabilities.

## Evidence

Command output from this machine on 2026-12-07. CI on the pull request re-runs `make test` (includes `TestLoadOrdering`) and the `iac` job (`check.sh`). CI does not record a new throughput number into this file.
