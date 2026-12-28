output "name_prefix" {
  description = "Name prefix from env.hcl."
  value       = var.name_prefix
}

output "enabled" {
  description = "Whether the cluster resources are created."
  value       = var.enabled
}

output "cluster_name" {
  description = "EKS cluster name."
  value       = var.cluster_name
}

output "cluster_arn" {
  description = "Empty when enabled is false."
  value       = var.enabled ? module.eks[0].cluster_arn : ""
}

output "cluster_endpoint" {
  description = "Empty when enabled is false."
  value       = var.enabled ? module.eks[0].cluster_endpoint : ""
}

output "cluster_certificate_authority" {
  description = "Base64 CA data. Empty when enabled is false."
  value       = var.enabled ? module.eks[0].cluster_certificate_authority_data : ""
}

output "oidc_provider_arn" {
  description = "IRSA provider. Empty when enabled is false; the iam unit creates no roles then."
  value       = var.enabled ? module.eks[0].oidc_provider_arn : ""
}

output "oidc_provider_url" {
  description = "IRSA issuer without https://. Empty when enabled is false."
  value       = var.enabled ? replace(module.eks[0].cluster_oidc_issuer_url, "https://", "") : ""
}

output "node_security_group_id" {
  description = "Node security group. Empty when enabled is false."
  value       = var.enabled ? module.eks[0].node_security_group_id : ""
}

output "lb_controller_role_arn" {
  description = "IRSA role for the AWS Load Balancer Controller. Empty when enabled is false."
  value       = var.enabled ? module.lb_controller_irsa[0].arn : ""
}

output "kubernetes_version" {
  value = var.kubernetes_version
}

output "vpc_id" {
  value = var.vpc_id
}

output "private_subnet_ids" {
  value = var.private_subnet_ids
}

output "public_subnet_ids" {
  value = var.public_subnet_ids
}

output "endpoint_public_access" {
  value = var.endpoint_public_access
}

output "endpoint_private_access" {
  value = var.endpoint_private_access
}

output "requested_node_group" {
  value = {
    instance_types = var.node_instance_types
    subnet_ids     = var.private_subnet_ids
  }
}

output "tags" {
  value = var.tags
}

output "implemented" {
  description = "True when the cluster exists. control-plane uses this to allow an install."
  value       = local.implemented
}
