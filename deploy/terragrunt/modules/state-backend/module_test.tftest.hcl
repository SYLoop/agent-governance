mock_provider "aws" {
  mock_resource "aws_kms_key" {
    defaults = {
      arn    = "arn:aws:kms:us-east-1:aws:key/state"
      key_id = "state"
    }
  }

  mock_resource "aws_s3_bucket" {
    defaults = {
      arn = "arn:aws:s3:::agent-governance-tfstate-placeholder"
      id  = "agent-governance-tfstate-placeholder"
    }
  }
}

run "locked_and_encrypted" {
  command = plan

  variables {
    name_prefix     = "ag-tfstate"
    bucket_name     = "agent-governance-tfstate-placeholder"
    lock_table_name = "agent-governance-tfstate-lock"
  }

  assert {
    condition     = aws_s3_bucket_versioning.state.versioning_configuration[0].status == "Enabled"
    error_message = "The state bucket must keep versions."
  }

  assert {
    condition     = aws_s3_bucket_public_access_block.state.block_public_acls && aws_s3_bucket_public_access_block.state.block_public_policy && aws_s3_bucket_public_access_block.state.ignore_public_acls && aws_s3_bucket_public_access_block.state.restrict_public_buckets
    error_message = "The state bucket must block public access."
  }

  assert {
    condition = one([
      for rule in aws_s3_bucket_server_side_encryption_configuration.state.rule : one(rule.apply_server_side_encryption_by_default).sse_algorithm
    ]) == "aws:kms"
    error_message = "The state bucket must use the customer managed key."
  }

  assert {
    condition     = aws_kms_key.this.enable_key_rotation == true
    error_message = "The state key must rotate."
  }

  assert {
    condition     = aws_dynamodb_table.lock.hash_key == "LockID" && aws_dynamodb_table.lock.server_side_encryption[0].enabled && aws_dynamodb_table.lock.point_in_time_recovery[0].enabled && aws_dynamodb_table.lock.deletion_protection_enabled
    error_message = "The lock table must use LockID, encryption, point-in-time recovery, and deletion protection."
  }

  assert {
    condition     = strcontains(aws_s3_bucket_policy.state.policy, "aws:SecureTransport") && strcontains(aws_s3_bucket_policy.logs.policy, "aws:SecureTransport")
    error_message = "State and log buckets must deny non-TLS requests."
  }
}

run "rejects_account_id_in_bucket" {
  command = plan

  variables {
    name_prefix     = "ag-tfstate"
    bucket_name     = format("agent-governance-%012d", 0)
    lock_table_name = "agent-governance-tfstate-lock"
  }

  expect_failures = [var.bucket_name]
}
