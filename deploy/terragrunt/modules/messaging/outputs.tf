output "implemented" {
  description = "True once this module creates the topics and queues."
  value       = local.implemented
}

output "kms_key_arn" {
  description = "Key used to encrypt topics and queues."
  value       = var.kms_key_arn
}

output "audit_topic_name" {
  description = "SNS FIFO topic name for audit events."
  value       = local.names.audit_topic
}

output "alert_topic_name" {
  description = "SNS FIFO topic name for budget and danger alerts."
  value       = local.names.alert_topic
}

output "audit_queue_name" {
  description = "SQS FIFO queue name for the audit pipeline."
  value       = local.names.audit_queue
}

output "audit_dlq_name" {
  description = "Dead-letter queue name for the audit pipeline."
  value       = local.names.audit_dlq
}

output "alert_queue_name" {
  description = "SQS FIFO queue name for the alert pipeline."
  value       = local.names.alert_queue
}

output "alert_dlq_name" {
  description = "Dead-letter queue name for the alert pipeline."
  value       = local.names.alert_dlq
}

output "audit_topic_arn" {
  description = "SNS topic ARN for audit events."
  value       = aws_sns_topic.audit.arn
}

output "alert_topic_arn" {
  description = "SNS topic ARN for budget and danger alerts."
  value       = aws_sns_topic.alert.arn
}

output "audit_queue_arn" {
  description = "SQS queue ARN for the audit pipeline."
  value       = aws_sqs_queue.audit.arn
}

output "audit_queue_url" {
  description = "SQS queue URL for the audit pipeline."
  value       = aws_sqs_queue.audit.url
}

output "audit_dlq_arn" {
  description = "Dead-letter queue ARN for the audit pipeline."
  value       = aws_sqs_queue.audit_dlq.arn
}

output "audit_dlq_url" {
  description = "Dead-letter queue URL for the audit pipeline."
  value       = aws_sqs_queue.audit_dlq.url
}

output "alert_queue_arn" {
  description = "SQS queue ARN for the alert pipeline."
  value       = aws_sqs_queue.alert.arn
}

output "alert_queue_url" {
  description = "SQS queue URL for the alert pipeline."
  value       = aws_sqs_queue.alert.url
}

output "alert_dlq_arn" {
  description = "Dead-letter queue ARN for the alert pipeline."
  value       = aws_sqs_queue.alert_dlq.arn
}

output "alert_dlq_url" {
  description = "Dead-letter queue URL for the alert pipeline."
  value       = aws_sqs_queue.alert_dlq.url
}

output "publish_policy_arn" {
  description = "IAM policy that can publish to the topics and encrypt with the data key."
  value       = aws_iam_policy.publish.arn
}

output "consume_policy_arn" {
  description = "IAM policy that can read the source queues and decrypt with the data key."
  value       = aws_iam_policy.consume.arn
}

output "redrive_policy_arn" {
  description = "IAM policy that can read the dead-letter queues and start a redrive."
  value       = aws_iam_policy.redrive.arn
}

output "nats_subjects" {
  description = "In-cluster NATS subjects for kill, approval, audit, and alert."
  value       = local.nats_subjects
}

output "tags" {
  description = "Tags applied to the topics, queues, and policies."
  value       = var.tags
}
