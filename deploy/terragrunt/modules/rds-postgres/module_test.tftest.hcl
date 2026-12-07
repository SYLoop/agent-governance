mock_provider "aws" {
  mock_resource "aws_iam_role" {
    defaults = {
      arn = "arn:aws:iam::aws:role/rds-monitoring"
    }
  }
}

run "private_encrypted" {
  command = plan

  variables {
    name_prefix           = "ag-test"
    subnet_ids            = ["subnet-mock-a", "subnet-mock-b"]
    security_group_id     = "sg-mock-postgres"
    kms_key_arn           = "arn:aws:kms:us-east-1:aws:key/mock"
    instance_class        = "db.t4g.micro"
    multi_az              = false
    allocated_storage     = 20
    backup_retention_days = 7
  }

  assert {
    condition     = aws_db_instance.this.publicly_accessible == false && aws_db_instance.this.storage_encrypted == true && aws_db_instance.this.deletion_protection == true && aws_db_instance.this.skip_final_snapshot == false
    error_message = "RDS must be private, encrypted, protected from deletion, and snapshotted before destroy."
  }

  assert {
    condition     = aws_db_instance.this.manage_master_user_password == true && aws_db_instance.this.iam_database_authentication_enabled == true && aws_db_instance.this.performance_insights_enabled == true
    error_message = "RDS must manage the master password, allow IAM auth, and enable Performance Insights."
  }

  assert {
    condition     = contains(aws_db_instance.this.enabled_cloudwatch_logs_exports, "postgresql") && aws_db_parameter_group.this.family == "postgres16"
    error_message = "PostgreSQL logs must be exported and TLS is forced by the postgres16 parameter group."
  }

  assert {
    condition     = random_password.app.length == 32 && random_password.app.special == false
    error_message = "The app password must be generated, 32 characters, and not a value in this repository."
  }

  assert {
    condition     = aws_secretsmanager_secret.app.kms_key_id == var.kms_key_arn && aws_secretsmanager_secret.app.recovery_window_in_days == 30
    error_message = "The app secret must use the customer managed key."
  }
}
