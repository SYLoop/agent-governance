output "address" {
  description = "RDS endpoint hostname. The Helm chart uses this as postgres.external.host."
  value       = aws_db_instance.this.address
}

output "port" {
  description = "RDS port."
  value       = aws_db_instance.this.port
}

output "database_name" {
  description = "Database name."
  value       = var.database_name
}

output "username" {
  description = "Master username. The password stays in the AWS-managed secret."
  value       = var.username
}

output "app_username" {
  description = "Application role name. The password stays in app_secret_arn."
  value       = var.app_username
}

output "master_secret_arn" {
  description = "AWS-managed secret for the master password. Empty in a mock plan that has not filled the computed attribute. The password is not an output."
  value       = try(aws_db_instance.this.master_user_secret[0].secret_arn, "")
}

output "app_secret_arn" {
  description = "Secret that holds the governance_app password. The password is not an output."
  value       = aws_secretsmanager_secret.app.arn
}

output "identifier" {
  description = "RDS instance identifier."
  value       = aws_db_instance.this.identifier
}
