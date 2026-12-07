# BUILD-REPORT

Package: deploy/terragrunt/messaging, services/messaging, and the Helm NATS JetStream addition
Component: WP1c — AWS messaging + NATS
Date: 2026-12-07
Commit: implementation on `wp1c-messaging`, based on `ee6b7f557efe75db8276976fd908d250f749b4f0` (WP3 on main).

## What was built

SNS and SQS fan-out in the existing `deploy/terragrunt/modules/messaging` module. It creates two SNS FIFO topics (audit, alert), an SQS FIFO queue and a FIFO dead-letter queue for each, redrive policies, redrive-allow policies, and queue policies that allow `sqs:SendMessage` only from the matching topic. Topics and queues use `kms_master_key_id` from the kms module. The kms key policy, built with `jsonencode` and `aws_caller_identity`, lets this account's IAM grant key use and lets `sns.amazonaws.com` and `sqs.amazonaws.com` encrypt when `aws:SourceAccount` is the caller account. The account id is not written in the repo.

IAM is three policies, each with named ARNs and no wildcard resource: publish (`sns:Publish`, `kms:GenerateDataKey`, `kms:Decrypt`), consume (receive and delete on the source queues, `kms:Decrypt`), and redrive (read and move messages on the dead-letter queues). No roles are created here. WP1b can attach the policy ARNs once IRSA exists.

`live/dev` and `live/prod` unit files stay identical. Receive count, visibility, and retention come from `env.hcl`. Dev uses 3 receives, 30 second visibility, and 4 day source retention. Prod uses 5 receives, 60 second visibility, and 14 day source retention. Both keep dead letters for 14 days. Names keep the WP1a prefixes and add the `.fifo` suffix FIFO requires.

The Helm chart and Compose pin `nats:2.12.15-alpine`. The Go tests embed `github.com/nats-io/nats-server/v2` v2.12.15, the latest 2.12 patch. v2.11.10 was the version Grype flagged (nine high advisories, including ones fixed in 2.12.9 and 2.12.12). The pod runs JetStream with a file store on a PVC. A Job renders stream `AGENT_EVENTS` (subjects `agent-governance.kill.>`, `approval.>`, `audit.>`, `alert.>`), durable consumer `control-plane` with `max_deliver` 5, and stream `AGENT_EVENTS_DLQ` on `agent-governance.dlq.>`. External Postgres, external Redis, `existingSecret`, and the OpenTelemetry stack are unchanged. The API receives `GOVERNANCE_NATS_URL` and connects only when `GOVERNANCE_MESSAGING_BACKEND` is set.

`services/messaging` is the publisher/consumer. `Open` selects `nats` or `sns`. The control plane calls it after a successful kill engage, kill release, or audit append when a backend is configured. Publish errors are logged and do not fail the HTTP request.

## Commands

Working directory: repository root unless noted. Go 1.27.4. OpenTofu 1.13.11, Terragrunt 1.2.4, TFLint 0.66.0, Trivy 0.77.0, Helm 3.16.4. `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`, and `AWS_PROFILE` were unset during `check.sh`. `AWS_EC2_METADATA_DISABLED=true` inside that script.

```sh
bash deploy/terragrunt/scripts/check.sh
```

```sh
cd services/messaging && go test -count=1 -timeout 120s .
cd services/messaging && go test -race -count=1 -timeout 120s .
cd services/api && go test -count=1 -timeout 180s .
cd services/messaging && golangci-lint run --build-tags integration ./...
cd services/api && golangci-lint run --build-tags integration ./...
```

The rendered stream, consumer, and DLQ JSON were unmarshaled into `jetstream.StreamConfig` / `ConsumerConfig` and created on an embedded NATS server 2.12.15. The server accepted `AGENT_EVENTS`, consumer `control-plane`, and `AGENT_EVENTS_DLQ`.

## Test results

`check.sh` exited 0. Ten modules validated. Messaging `tofu test`: 2 passed (`encrypts_and_redrives`, `rejects_a_missing_key`). KMS and control-plane tests passed. TFLint reported no issues. Trivy HIGH/CRITICAL and LOW/MEDIUM reported 0 misconfigurations on all 10 modules. Helm templates rendered JetStream, the DLQ stream, external Postgres/Redis behavior, and the OpenTelemetry collector.

`go test` in `services/messaging` passed, including the load test, after the bump to nats-server v2.12.15. `go build` of `services/messaging` and `services/api` passed. `bash scripts/supply-chain.sh` (Syft 1.57.2, Grype 0.122.1 `--fail-on high`, govulncheck v1.10.0, npm audit) exited 0. Grype printed `No vulnerabilities found`. govulncheck printed `No vulnerabilities found` for every module, including `services/messaging`. Detail and the measured numbers are in `TEST-REPORT.md`.

## Evidence

`deploy/terragrunt/scripts/check.sh` output on this machine, 2026-12-07. Load lines from `go test -run TestLoadOrdering -v` are quoted in `TEST-REPORT.md`. The embedded NATS program printed `accepted AGENT_EVENTS control-plane AGENT_EVENTS_DLQ`.

## Honest negatives

No `tofu apply`. No `terragrunt run --all plan`. No AWS API call. The SNS/SQS load test uses an in-process FIFO fake. It does not measure live SQS. LocalStack was not run. The Helm Job's `nats` CLI was not executed; the JSON it would submit was accepted by the server library. Docker is not available here, so the chart was not installed into a cluster. The EKS module is still a stub.

Throughput moved between two runs on this VM (NATS about 18k/s and about 22k/s). Those are samples of 2000 messages, not a capacity claim.

## Out of scope

WP1b (EKS, IRSA attach, live plan, apply). WP1d (GitLab CI). Kinesis, because the Real-Time Data Platform Kafka/CDC decision already covers that streaming case. A second streaming stack was not added.
