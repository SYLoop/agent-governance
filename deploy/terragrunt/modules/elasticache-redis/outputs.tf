output "primary_endpoint_address" {
  description = "Primary endpoint. The Helm chart uses this as redis.external.host."
  value       = aws_elasticache_replication_group.this.primary_endpoint_address
}

output "port" {
  description = "Redis port."
  value       = aws_elasticache_replication_group.this.port
}

output "secret_arn" {
  description = "Secret that holds the AUTH token. The token is not an output."
  value       = aws_secretsmanager_secret.auth.arn
}
