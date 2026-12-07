# ADR — Agent event messaging

Status: accepted for this product. Scope: personal-project / sole-operator.

## Decision

The control plane publishes agent events through one Go interface (`services/messaging`). The deployment picks the backend.

| Path | Where it runs | What it carries |
|---|---|---|
| NATS JetStream | In the cluster, including non-AWS self-host | Kill switch, approvals, and the same audit and alert roles when SNS is not available |
| SNS + SQS FIFO | AWS installs only | Durable audit buffering and alert fan-out. Kill and approval events can use the alert topic, and the ordering key is still the subject |
| Kinesis | Not built | See below |

## Why NATS

Kill and approval messages need fan-out and low latency inside the cluster. JetStream gives a subject per event kind and group (`agent-governance.<kind>.<group>`), explicit ack, `max_deliver`, and a separate dead-letter stream on `agent-governance.dlq.>`. A self-host that is not on AWS uses this same bus for audit and alerts. The product does not require an AWS account to run.

## Why SNS and SQS

On AWS, audit ingest must survive a spike without dropping records, and alerts (budget, danger) need a durable fan-out. The messaging module creates two SNS FIFO topics, each subscribed to an SQS FIFO queue, each queue with a dead-letter queue and a redrive policy. Topics and queues use the customer managed key from the `kms` module. IAM policies name those ARNs. FIFO message groups are the event subject, which is the per-subject ordering key. Dev and prod differ only in `env.hcl` (receive count, visibility, retention).

## Why there is no Kinesis

Kinesis is covered by the Real-Time Data Platform's Kafka/CDC design decision. This package does not build a second streaming stack.

Kinesis Data Streams is the AWS durable log, in the same role Kafka has in that platform: ordered, retained, replayable event streams and CDC. Agent governance does not need that log for its control and audit fan-out. Those are queue workloads (deliver, ack, dead-letter). NATS JetStream and SNS/SQS already cover them. Adding Kinesis would be a third system for the same job.

## What this does not decide

A live AWS apply is still gated on an AWS login. The EKS cluster is still the WP1b stub. Competing consumers, multi-region streams, and a measured live SQS throughput number are outside this decision.
