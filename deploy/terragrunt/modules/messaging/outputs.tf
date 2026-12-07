output "enabled" {
  description = "Always false in WP1a. The validation rejects true."
  value       = var.enabled
}

output "implemented" {
  description = "Always false in WP1a. True once WP1c creates the topics and queues."
  value       = local.implemented
}

output "kms_key_arn" {
  description = "Key WP1c will use. Empty until the kms unit has been applied."
  value       = var.kms_key_arn
}

output "audit_topic_name" {
  description = "SNS topic name for audit events."
  value       = local.audit_topic_name
}

output "alert_topic_name" {
  description = "SNS topic name for budget and danger alerts."
  value       = local.alert_topic_name
}

output "audit_queue_name" {
  description = "SQS queue name for the audit pipeline."
  value       = local.audit_queue_name
}

output "audit_dlq_name" {
  description = "Dead-letter queue name for the audit pipeline."
  value       = local.audit_dlq_name
}

output "audit_topic_arn" {
  description = "Empty until WP1c creates the topic."
  value       = ""
}

output "alert_topic_arn" {
  description = "Empty until WP1c creates the topic."
  value       = ""
}

output "audit_queue_arn" {
  description = "Empty until WP1c creates the queue."
  value       = ""
}

output "audit_queue_url" {
  description = "Empty until WP1c creates the queue."
  value       = ""
}

output "audit_dlq_arn" {
  description = "Empty until WP1c creates the dead-letter queue."
  value       = ""
}

output "nats_subjects" {
  description = "In-cluster NATS subjects for kill, approval, audit, and alert."
  value       = local.nats_subjects
}

output "tags" {
  description = "Tags forwarded for WP1c."
  value       = var.tags
}
