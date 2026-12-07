# WP1c owns SNS, SQS, the dead-letter queue, and the NATS deployment.
# NATS is the control path (kill switch and approvals). SNS and SQS are the
# durable audit and alert path on AWS. This module publishes the names and
# the subject map so the control-plane unit can take them now.
#
# TODO(WP1c): add the topics, queues, and encryption, then delete the enabled validation.

locals {
  implemented      = false
  audit_topic_name = var.audit_topic_name != "" ? var.audit_topic_name : "${var.name_prefix}-audit"
  alert_topic_name = var.alert_topic_name != "" ? var.alert_topic_name : "${var.name_prefix}-alert"
  audit_queue_name = var.audit_queue_name != "" ? var.audit_queue_name : "${var.name_prefix}-audit"
  audit_dlq_name   = var.audit_dlq_name != "" ? var.audit_dlq_name : "${var.name_prefix}-audit-dlq"
  nats_subjects = {
    kill     = "${var.nats_subject_prefix}.kill"
    approval = "${var.nats_subject_prefix}.approval"
    audit    = "${var.nats_subject_prefix}.audit"
    alert    = "${var.nats_subject_prefix}.alert"
  }
}
