# WP1b owns the cluster. This module is the interface that package fills:
# aws_eks_cluster, a managed node group, the IRSA OIDC provider, the VPC CNI,
# the EBS CSI driver, and the AWS Load Balancer Controller. WP1b stops at
# plan and a runbook until an AWS login exists, so this module creates no
# AWS resources.
#
# TODO(WP1b): add those resources and delete the enabled validation.

locals {
  implemented = false
}
