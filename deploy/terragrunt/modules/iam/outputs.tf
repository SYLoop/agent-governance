output "role_arns" {
  description = "IRSA role ARNs keyed by service account. Empty until WP1b supplies the OIDC provider."
  value       = { for name, role in aws_iam_role.service : name => role.arn }
}

output "implemented" {
  description = "True when IRSA roles exist. WP1a reports false."
  value       = length(aws_iam_role.service) > 0
}
