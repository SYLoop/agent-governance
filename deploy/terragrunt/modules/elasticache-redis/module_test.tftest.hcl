mock_provider "aws" {
  mock_resource "aws_elasticache_replication_group" {
    defaults = {
      primary_endpoint_address = "redis.mock.internal"
    }
  }
}

run "encrypted" {
  command = plan

  variables {
    name_prefix             = "ag-test"
    subnet_ids              = ["subnet-mock-a", "subnet-mock-b"]
    azs                     = ["us-east-1a", "us-east-1b"]
    security_group_id       = "sg-mock-redis"
    kms_key_arn             = "arn:aws:kms:us-east-1:aws:key/mock"
    node_type               = "cache.t4g.micro"
    node_count              = 1
    snapshot_retention_days = 7
  }

  assert {
    condition     = aws_elasticache_replication_group.this.at_rest_encryption_enabled && aws_elasticache_replication_group.this.transit_encryption_enabled && aws_elasticache_replication_group.this.kms_key_id == var.kms_key_arn
    error_message = "Redis must encrypt at rest and in transit with the customer managed key."
  }

  assert {
    condition     = aws_elasticache_replication_group.this.automatic_failover_enabled == false && aws_elasticache_replication_group.this.multi_az_enabled == false
    error_message = "A single node must not claim Multi-AZ."
  }

  assert {
    condition     = random_password.auth.length == 32 && aws_secretsmanager_secret.auth.recovery_window_in_days == 30
    error_message = "The AUTH token must be generated and stored in Secrets Manager."
  }

  assert {
    condition     = aws_elasticache_parameter_group.this.family == "redis7" && aws_elasticache_replication_group.this.parameter_group_name == aws_elasticache_parameter_group.this.name
    error_message = "Redis must use a custom parameter group, not the AWS default."
  }
}

run "multi_az" {
  command = plan

  variables {
    name_prefix             = "ag-test"
    subnet_ids              = ["subnet-mock-a", "subnet-mock-b"]
    azs                     = ["us-east-1a", "us-east-1b"]
    security_group_id       = "sg-mock-redis"
    kms_key_arn             = "arn:aws:kms:us-east-1:aws:key/mock"
    node_type               = "cache.t4g.micro"
    node_count              = 2
    snapshot_retention_days = 7
  }

  assert {
    condition     = aws_elasticache_replication_group.this.automatic_failover_enabled && aws_elasticache_replication_group.this.multi_az_enabled && aws_elasticache_replication_group.this.num_cache_clusters == 2
    error_message = "Two nodes must enable Multi-AZ and automatic failover."
  }
}
