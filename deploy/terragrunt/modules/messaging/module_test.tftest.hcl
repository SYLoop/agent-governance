run "names_without_resources" {
  command = plan

  variables {
    name_prefix = "ag-test"
    kms_key_arn = "arn:aws:kms:us-east-1:aws:key/mock"
  }

  assert {
    condition     = output.implemented == false && output.audit_topic_arn == "" && output.audit_queue_url == "" && output.audit_dlq_arn == ""
    error_message = "WP1a must not claim SNS or SQS exists."
  }

  assert {
    condition     = output.audit_topic_name == "ag-test-audit" && output.alert_topic_name == "ag-test-alert" && output.audit_dlq_name == "ag-test-audit-dlq"
    error_message = "Topic and queue names must be stable for WP1c."
  }

  assert {
    condition     = output.nats_subjects.kill == "agent-governance.kill" && output.nats_subjects.approval == "agent-governance.approval"
    error_message = "NATS subjects for the kill switch and approvals must be published."
  }
}

run "rejects_enabled" {
  command = plan

  variables {
    name_prefix = "ag-test"
    kms_key_arn = "arn:aws:kms:us-east-1:aws:key/mock"
    enabled     = true
  }

  expect_failures = [var.enabled]
}
