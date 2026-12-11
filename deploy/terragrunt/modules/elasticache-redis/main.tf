resource "random_password" "auth" {
  length  = 32
  special = false
}

resource "aws_elasticache_subnet_group" "this" {
  name        = "${var.name_prefix}-redis"
  description = "Private subnets for the control-plane cache."
  subnet_ids  = var.subnet_ids
  tags        = merge(var.tags, { Name = "${var.name_prefix}-redis" })
}

resource "aws_elasticache_parameter_group" "this" {
  name        = "${var.name_prefix}-redis7"
  family      = "redis7"
  description = "Control-plane Redis parameters. A custom group can be edited; the AWS default cannot."
  tags        = merge(var.tags, { Name = "${var.name_prefix}-redis7" })
}

resource "aws_elasticache_replication_group" "this" {
  replication_group_id        = "${var.name_prefix}-redis"
  description                 = "Control-plane Redis."
  engine                      = "redis"
  engine_version              = var.engine_version
  node_type                   = var.node_type
  num_cache_clusters          = var.node_count
  parameter_group_name        = aws_elasticache_parameter_group.this.name
  port                        = 6379
  subnet_group_name           = aws_elasticache_subnet_group.this.name
  security_group_ids          = [var.security_group_id]
  at_rest_encryption_enabled  = true
  transit_encryption_enabled  = true
  kms_key_id                  = var.kms_key_arn
  auth_token                  = random_password.auth.result
  automatic_failover_enabled  = var.node_count > 1
  multi_az_enabled            = var.node_count > 1
  snapshot_retention_limit    = var.snapshot_retention_days
  snapshot_window             = "03:00-04:00"
  maintenance_window          = "sun:04:00-sun:05:00"
  auto_minor_version_upgrade  = true
  apply_immediately           = false
  preferred_cache_cluster_azs = slice(var.azs, 0, var.node_count)
  tags                        = merge(var.tags, { Name = "${var.name_prefix}-redis" })
}

resource "aws_secretsmanager_secret" "auth" {
  name                    = "${var.name_prefix}/redis"
  description             = "Redis AUTH token. The token is not a Terraform output."
  kms_key_id              = var.kms_key_arn
  recovery_window_in_days = var.ephemeral ? 0 : 30
  tags                    = merge(var.tags, { Name = "${var.name_prefix}-redis" })
}

resource "aws_secretsmanager_secret_version" "auth" {
  secret_id = aws_secretsmanager_secret.auth.id
  secret_string = jsonencode({
    auth_token = random_password.auth.result
    host       = aws_elasticache_replication_group.this.primary_endpoint_address
    port       = aws_elasticache_replication_group.this.port
  })
}
