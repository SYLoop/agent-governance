output "name_prefix" {
  description = "Name prefix WP1b will use. WP1a creates no resources from it."
  value       = var.name_prefix
}

output "enabled" {
  description = "Always false in WP1a. The validation rejects true."
  value       = var.enabled
}

output "cluster_name" {
  description = "Requested cluster name. No cluster is created."
  value       = var.cluster_name
}

output "cluster_arn" {
  description = "Empty until WP1b creates the cluster."
  value       = ""
}

output "cluster_endpoint" {
  description = "Empty until WP1b creates the cluster."
  value       = ""
}

output "cluster_certificate_authority" {
  description = "Empty until WP1b creates the cluster. Not a certificate."
  value       = ""
}

output "oidc_provider_arn" {
  description = "Empty until WP1b creates the IRSA provider. The iam unit creates no roles while this is empty."
  value       = ""
}

output "oidc_provider_url" {
  description = "Empty until WP1b creates the IRSA provider."
  value       = ""
}

output "node_security_group_id" {
  description = "Empty until WP1b creates the node group."
  value       = ""
}

output "kubernetes_version" {
  description = "Kubernetes version WP1b will request."
  value       = var.kubernetes_version
}

output "vpc_id" {
  description = "VPC the cluster will use."
  value       = var.vpc_id
}

output "private_subnet_ids" {
  description = "Private subnets the node group will use."
  value       = var.private_subnet_ids
}

output "public_subnet_ids" {
  description = "Public subnets the load balancer will use."
  value       = var.public_subnet_ids
}

output "endpoint_public_access" {
  description = "Always false in WP1a."
  value       = var.endpoint_public_access
}

output "endpoint_private_access" {
  description = "Private API access WP1b should keep."
  value       = var.endpoint_private_access
}

output "requested_node_group" {
  description = "Node group shape WP1b will create. This module does not create it."
  value = {
    instance_types = var.node_instance_types
    subnet_ids     = var.private_subnet_ids
  }
}

output "tags" {
  description = "Tags forwarded for WP1b."
  value       = var.tags
}

output "implemented" {
  description = "Always false in WP1a. control-plane uses this to refuse an install."
  value       = local.implemented
}
