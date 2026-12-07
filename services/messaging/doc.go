// Package messaging publishes and consumes agent events.
//
// NATS JetStream is the in-cluster bus (kill switch, approvals, and the
// self-hosted audit path). SNS and SQS are the AWS audit and alert path.
// Open selects one backend. The SNS path in tests uses an in-process FIFO
// fake; it does not call AWS.
package messaging
