# SNS FIFO topics fan agent events out to SQS FIFO queues.
# Each queue has a dead-letter queue and a redrive policy.
# Per-group ordering is the FIFO message group (the event subject).
# NATS JetStream is the in-cluster bus and is declared in the Helm chart.
# This module publishes the subject map the control plane uses for both.

locals {
  implemented = true
  audit_topic_name = (
    var.audit_topic_name != "" ? var.audit_topic_name : "${var.name_prefix}-audit"
  )
  alert_topic_name = (
    var.alert_topic_name != "" ? var.alert_topic_name : "${var.name_prefix}-alert"
  )
  audit_queue_name = (
    var.audit_queue_name != "" ? var.audit_queue_name : "${var.name_prefix}-audit"
  )
  audit_dlq_name = (
    var.audit_dlq_name != "" ? var.audit_dlq_name : "${var.name_prefix}-audit-dlq"
  )
  alert_queue_name = (
    var.alert_queue_name != "" ? var.alert_queue_name : "${var.name_prefix}-alert"
  )
  alert_dlq_name = (
    var.alert_dlq_name != "" ? var.alert_dlq_name : "${var.name_prefix}-alert-dlq"
  )
  names = {
    audit_topic = endswith(local.audit_topic_name, ".fifo") ? local.audit_topic_name : "${local.audit_topic_name}.fifo"
    alert_topic = endswith(local.alert_topic_name, ".fifo") ? local.alert_topic_name : "${local.alert_topic_name}.fifo"
    audit_queue = endswith(local.audit_queue_name, ".fifo") ? local.audit_queue_name : "${local.audit_queue_name}.fifo"
    audit_dlq   = endswith(local.audit_dlq_name, ".fifo") ? local.audit_dlq_name : "${local.audit_dlq_name}.fifo"
    alert_queue = endswith(local.alert_queue_name, ".fifo") ? local.alert_queue_name : "${local.alert_queue_name}.fifo"
    alert_dlq   = endswith(local.alert_dlq_name, ".fifo") ? local.alert_dlq_name : "${local.alert_dlq_name}.fifo"
  }
  nats_subjects = {
    kill     = "${var.nats_subject_prefix}.kill"
    approval = "${var.nats_subject_prefix}.approval"
    audit    = "${var.nats_subject_prefix}.audit"
    alert    = "${var.nats_subject_prefix}.alert"
  }
}

resource "aws_sns_topic" "audit" {
  name                        = local.names.audit_topic
  fifo_topic                  = true
  content_based_deduplication = false
  kms_master_key_id           = var.kms_key_arn
  tags                        = merge(var.tags, { Name = local.names.audit_topic })
}

resource "aws_sns_topic" "alert" {
  name                        = local.names.alert_topic
  fifo_topic                  = true
  content_based_deduplication = false
  kms_master_key_id           = var.kms_key_arn
  tags                        = merge(var.tags, { Name = local.names.alert_topic })
}

resource "aws_sqs_queue" "audit_dlq" {
  name                              = local.names.audit_dlq
  fifo_queue                        = true
  content_based_deduplication       = false
  deduplication_scope               = "messageGroup"
  fifo_throughput_limit             = "perMessageGroupId"
  message_retention_seconds         = var.dlq_message_retention_seconds
  kms_master_key_id                 = var.kms_key_arn
  kms_data_key_reuse_period_seconds = 300
  tags                              = merge(var.tags, { Name = local.names.audit_dlq })
}

resource "aws_sqs_queue" "alert_dlq" {
  name                              = local.names.alert_dlq
  fifo_queue                        = true
  content_based_deduplication       = false
  deduplication_scope               = "messageGroup"
  fifo_throughput_limit             = "perMessageGroupId"
  message_retention_seconds         = var.dlq_message_retention_seconds
  kms_master_key_id                 = var.kms_key_arn
  kms_data_key_reuse_period_seconds = 300
  tags                              = merge(var.tags, { Name = local.names.alert_dlq })
}

resource "aws_sqs_queue" "audit" {
  name                              = local.names.audit_queue
  fifo_queue                        = true
  content_based_deduplication       = false
  deduplication_scope               = "messageGroup"
  fifo_throughput_limit             = "perMessageGroupId"
  visibility_timeout_seconds        = var.visibility_timeout_seconds
  message_retention_seconds         = var.message_retention_seconds
  kms_master_key_id                 = var.kms_key_arn
  kms_data_key_reuse_period_seconds = 300
  tags                              = merge(var.tags, { Name = local.names.audit_queue })
}

resource "aws_sqs_queue" "alert" {
  name                              = local.names.alert_queue
  fifo_queue                        = true
  content_based_deduplication       = false
  deduplication_scope               = "messageGroup"
  fifo_throughput_limit             = "perMessageGroupId"
  visibility_timeout_seconds        = var.visibility_timeout_seconds
  message_retention_seconds         = var.message_retention_seconds
  kms_master_key_id                 = var.kms_key_arn
  kms_data_key_reuse_period_seconds = 300
  tags                              = merge(var.tags, { Name = local.names.alert_queue })
}

resource "aws_sqs_queue_redrive_policy" "audit" {
  queue_url = aws_sqs_queue.audit.id
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.audit_dlq.arn
    maxReceiveCount     = var.max_receive_count
  })
}

resource "aws_sqs_queue_redrive_policy" "alert" {
  queue_url = aws_sqs_queue.alert.id
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.alert_dlq.arn
    maxReceiveCount     = var.max_receive_count
  })
}

resource "aws_sqs_queue_redrive_allow_policy" "audit" {
  queue_url = aws_sqs_queue.audit_dlq.id
  redrive_allow_policy = jsonencode({
    redrivePermission = "byQueue"
    sourceQueueArns   = [aws_sqs_queue.audit.arn]
  })
}

resource "aws_sqs_queue_redrive_allow_policy" "alert" {
  queue_url = aws_sqs_queue.alert_dlq.id
  redrive_allow_policy = jsonencode({
    redrivePermission = "byQueue"
    sourceQueueArns   = [aws_sqs_queue.alert.arn]
  })
}

locals {
  audit_queue_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "AllowMatchingTopic"
      Effect    = "Allow"
      Principal = { Service = "sns.amazonaws.com" }
      Action    = "sqs:SendMessage"
      Resource  = aws_sqs_queue.audit.arn
      Condition = {
        ArnEquals = { "aws:SourceArn" = aws_sns_topic.audit.arn }
      }
    }]
  })
  alert_queue_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "AllowMatchingTopic"
      Effect    = "Allow"
      Principal = { Service = "sns.amazonaws.com" }
      Action    = "sqs:SendMessage"
      Resource  = aws_sqs_queue.alert.arn
      Condition = {
        ArnEquals = { "aws:SourceArn" = aws_sns_topic.alert.arn }
      }
    }]
  })
  publish_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid    = "PublishAgentEvents"
        Effect = "Allow"
        Action = "sns:Publish"
        Resource = [
          aws_sns_topic.audit.arn,
          aws_sns_topic.alert.arn,
        ]
      },
      {
        Sid    = "EncryptAgentEvents"
        Effect = "Allow"
        Action = [
          "kms:GenerateDataKey",
          "kms:Decrypt",
        ]
        Resource = var.kms_key_arn
      },
    ]
  })
  consume_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid    = "ConsumeAgentEvents"
        Effect = "Allow"
        Action = [
          "sqs:ReceiveMessage",
          "sqs:DeleteMessage",
          "sqs:ChangeMessageVisibility",
          "sqs:GetQueueAttributes",
          "sqs:GetQueueUrl",
        ]
        Resource = [
          aws_sqs_queue.audit.arn,
          aws_sqs_queue.alert.arn,
        ]
      },
      {
        Sid      = "DecryptAgentEvents"
        Effect   = "Allow"
        Action   = "kms:Decrypt"
        Resource = var.kms_key_arn
      },
    ]
  })
  redrive_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid    = "ReadDeadLetters"
      Effect = "Allow"
      Action = [
        "sqs:ReceiveMessage",
        "sqs:DeleteMessage",
        "sqs:GetQueueAttributes",
        "sqs:GetQueueUrl",
        "sqs:StartMessageMoveTask",
        "sqs:CancelMessageMoveTask",
        "sqs:ListMessageMoveTasks",
      ]
      Resource = [
        aws_sqs_queue.audit_dlq.arn,
        aws_sqs_queue.alert_dlq.arn,
      ]
    }]
  })
}

resource "aws_sqs_queue_policy" "audit" {
  queue_url = aws_sqs_queue.audit.id
  policy    = local.audit_queue_policy
}

resource "aws_sqs_queue_policy" "alert" {
  queue_url = aws_sqs_queue.alert.id
  policy    = local.alert_queue_policy
}

resource "aws_sns_topic_subscription" "audit" {
  topic_arn            = aws_sns_topic.audit.arn
  protocol             = "sqs"
  endpoint             = aws_sqs_queue.audit.arn
  raw_message_delivery = true

  depends_on = [aws_sqs_queue_policy.audit]
}

resource "aws_sns_topic_subscription" "alert" {
  topic_arn            = aws_sns_topic.alert.arn
  protocol             = "sqs"
  endpoint             = aws_sqs_queue.alert.arn
  raw_message_delivery = true

  depends_on = [aws_sqs_queue_policy.alert]
}

resource "aws_iam_policy" "publish" {
  name   = "${var.name_prefix}-messaging-publish"
  policy = local.publish_policy
  tags   = merge(var.tags, { Name = "${var.name_prefix}-messaging-publish" })
}

resource "aws_iam_policy" "consume" {
  name   = "${var.name_prefix}-messaging-consume"
  policy = local.consume_policy
  tags   = merge(var.tags, { Name = "${var.name_prefix}-messaging-consume" })
}

resource "aws_iam_policy" "redrive" {
  name   = "${var.name_prefix}-messaging-redrive"
  policy = local.redrive_policy
  tags   = merge(var.tags, { Name = "${var.name_prefix}-messaging-redrive" })
}
