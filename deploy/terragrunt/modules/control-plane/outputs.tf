output "release_name" {
  description = "Helm release name. Matches name_prefix so dev and prod do not collide."
  value       = var.name_prefix
}

output "chart_path" {
  description = "Helm chart WP1b installs once the cluster exists."
  value       = var.chart_path
}

output "helm_values" {
  description = "Values for deploy/helm/agent-governance. Passwords are omitted. postgres.existingSecret is the Kubernetes secret WP1b must create."
  value       = local.helm_values
}

output "secret_arns" {
  description = "Secrets Manager ARNs WP1b copies into the Kubernetes secret. These are ARNs, not passwords."
  value = {
    postgres_master = var.postgres.master_secret_arn
    postgres_app    = var.postgres.app_secret_arn
    redis           = var.redis.secret_arn
  }
}

output "install_ready" {
  description = "True only when the EKS module reports that the cluster exists. WP1a always reports false."
  value       = var.eks_implemented
}

output "tags" {
  description = "Tags forwarded from the live unit."
  value       = var.tags
}
