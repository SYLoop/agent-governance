mock_provider "aws" {}

# The mock provider fills computed ARNs with tokens the AWS provider rejects.
# These overrides are the same shape as the other modules' mock ARNs: the
# account token is "aws", not a 12-digit account id.
run "encrypts_and_redrives" {
  command = plan

  override_resource {
    target = aws_sns_topic.audit
    values = {
      arn = "arn:aws:sns:us-east-1:aws:ag-test-audit.fifo"
      id  = "arn:aws:sns:us-east-1:aws:ag-test-audit.fifo"
    }
  }

  override_resource {
    target = aws_sns_topic.alert
    values = {
      arn = "arn:aws:sns:us-east-1:aws:ag-test-alert.fifo"
      id  = "arn:aws:sns:us-east-1:aws:ag-test-alert.fifo"
    }
  }

  override_resource {
    target = aws_sqs_queue.audit
    values = {
      arn = "arn:aws:sqs:us-east-1:aws:ag-test-audit.fifo"
      id  = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit.fifo"
      url = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit.fifo"
    }
  }

  override_resource {
    target = aws_sqs_queue.alert
    values = {
      arn = "arn:aws:sqs:us-east-1:aws:ag-test-alert.fifo"
      id  = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert.fifo"
      url = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert.fifo"
    }
  }

  override_resource {
    target = aws_sqs_queue.audit_dlq
    values = {
      arn = "arn:aws:sqs:us-east-1:aws:ag-test-audit-dlq.fifo"
      id  = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit-dlq.fifo"
      url = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit-dlq.fifo"
    }
  }

  override_resource {
    target = aws_sqs_queue.alert_dlq
    values = {
      arn = "arn:aws:sqs:us-east-1:aws:ag-test-alert-dlq.fifo"
      id  = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert-dlq.fifo"
      url = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert-dlq.fifo"
    }
  }


  variables {
    name_prefix                   = "ag-test"
    kms_key_arn                   = "arn:aws:kms:us-east-1:aws:key/mock"
    max_receive_count             = 4
    visibility_timeout_seconds    = 45
    message_retention_seconds     = 345600
    dlq_message_retention_seconds = 1209600
  }

  assert {
    condition     = output.implemented == true
    error_message = "WP1c must create the topics and queues."
  }

  assert {
    condition     = output.audit_topic_name == "ag-test-audit.fifo" && output.alert_topic_name == "ag-test-alert.fifo" && output.audit_queue_name == "ag-test-audit.fifo" && output.audit_dlq_name == "ag-test-audit-dlq.fifo" && output.alert_queue_name == "ag-test-alert.fifo" && output.alert_dlq_name == "ag-test-alert-dlq.fifo"
    error_message = "FIFO names must keep the WP1a prefixes and add the .fifo suffix SQS and SNS require."
  }

  assert {
    condition     = aws_sns_topic.audit.kms_master_key_id == "arn:aws:kms:us-east-1:aws:key/mock" && aws_sns_topic.alert.kms_master_key_id == "arn:aws:kms:us-east-1:aws:key/mock" && aws_sqs_queue.audit.kms_master_key_id == "arn:aws:kms:us-east-1:aws:key/mock" && aws_sqs_queue.audit_dlq.kms_master_key_id == "arn:aws:kms:us-east-1:aws:key/mock" && aws_sqs_queue.alert.kms_master_key_id == "arn:aws:kms:us-east-1:aws:key/mock" && aws_sqs_queue.alert_dlq.kms_master_key_id == "arn:aws:kms:us-east-1:aws:key/mock"
    error_message = "Topics and queues must use the KMS key from the kms module."
  }

  assert {
    condition     = aws_sns_topic.audit.fifo_topic == true && aws_sqs_queue.audit.fifo_queue == true && aws_sqs_queue.audit.fifo_throughput_limit == "perMessageGroupId" && aws_sqs_queue.audit.deduplication_scope == "messageGroup"
    error_message = "Per-group ordering needs FIFO with per-message-group throughput."
  }

  assert {
    condition     = strcontains(aws_sqs_queue_redrive_policy.audit.redrive_policy, "\"maxReceiveCount\":4") && strcontains(aws_sqs_queue_redrive_policy.alert.redrive_policy, "\"maxReceiveCount\":4") && strcontains(aws_sqs_queue_redrive_allow_policy.audit.redrive_allow_policy, "byQueue") && strcontains(aws_sqs_queue_redrive_allow_policy.alert.redrive_allow_policy, "byQueue")
    error_message = "Each queue needs a redrive policy, and each dead-letter queue must allow that source."
  }

  assert {
    condition     = aws_sns_topic_subscription.audit.protocol == "sqs" && aws_sns_topic_subscription.alert.protocol == "sqs" && aws_sns_topic_subscription.audit.raw_message_delivery == true && aws_sns_topic_subscription.alert.raw_message_delivery == true
    error_message = "Each topic must fan out to its queue."
  }

  assert {
    condition     = !strcontains(aws_iam_policy.publish.policy, "\"*\"")
    error_message = "The publish policy must not use a wildcard resource."
  }

  assert {
    condition     = !strcontains(aws_iam_policy.consume.policy, "\"*\"")
    error_message = "The consume policy must not use a wildcard resource."
  }

  assert {
    condition     = !strcontains(aws_iam_policy.redrive.policy, "\"*\"")
    error_message = "The redrive policy must not use a wildcard resource."
  }

  assert {
    condition     = strcontains(aws_iam_policy.publish.policy, "sns:Publish") && strcontains(aws_iam_policy.publish.policy, "kms:GenerateDataKey")
    error_message = "The publish policy must allow sns:Publish and kms:GenerateDataKey."
  }

  assert {
    condition     = strcontains(aws_iam_policy.consume.policy, "sqs:ReceiveMessage") && strcontains(aws_iam_policy.consume.policy, "kms:Decrypt")
    error_message = "The consume policy must allow sqs:ReceiveMessage and kms:Decrypt."
  }

  assert {
    condition     = strcontains(aws_sqs_queue_policy.audit.policy, "sns.amazonaws.com") && strcontains(aws_sqs_queue_policy.audit.policy, "aws:SourceArn")
    error_message = "The audit queue policy must allow only the matching SNS topic."
  }

  assert {
    condition     = output.nats_subjects.kill == "agent-governance.kill" && output.nats_subjects.approval == "agent-governance.approval" && output.nats_subjects.audit == "agent-governance.audit" && output.nats_subjects.alert == "agent-governance.alert"
    error_message = "NATS subjects for the kill switch, approvals, audit, and alerts must stay stable."
  }
}

run "rejects_a_missing_key" {
  command = plan

  variables {
    name_prefix = "ag-test"
    kms_key_arn = ""
  }

  expect_failures = [var.kms_key_arn]
}
