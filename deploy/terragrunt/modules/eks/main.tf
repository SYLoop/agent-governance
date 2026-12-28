# WP1b: the product EKS cluster. Built on the community terraform-aws-modules
# EKS module (same as the platform-labs EKS drill) rather than hand-rolled IAM:
#  - EKS with API authentication (access entries), the cluster creator as
#    admin, control-plane logs, Secrets envelope-encrypted with the kms unit's key
#  - private API endpoint always on; the public endpoint only when asked and
#    only for the listed CIDRs (the operator's /32 for a lab run)
#  - add-ons: VPC CNI, CoreDNS, kube-proxy, EBS CSI (gp3 volumes for NATS and
#    the observability stack)
#  - one managed node group in the private subnets
#  - the IRSA OIDC provider, consumed by the iam unit and by the AWS Load
#    Balancer Controller role below
# enabled = false keeps the WP1a behaviour: no AWS resources, empty outputs.

locals {
  implemented = var.enabled
  tags        = merge(var.tags, { "agent-governance/cluster" = var.cluster_name })
}

module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 21.30"
  count   = var.enabled ? 1 : 0

  name               = var.cluster_name
  kubernetes_version = var.kubernetes_version

  vpc_id     = var.vpc_id
  subnet_ids = var.private_subnet_ids

  endpoint_private_access      = var.endpoint_private_access
  endpoint_public_access       = var.endpoint_public_access
  endpoint_public_access_cidrs = var.endpoint_public_access_cidrs

  authentication_mode                      = "API"
  enable_cluster_creator_admin_permissions = true

  create_kms_key = var.kms_key_arn == ""
  encryption_config = {
    provider_key_arn = var.kms_key_arn == "" ? null : var.kms_key_arn
    resources        = ["secrets"]
  }

  enabled_log_types                      = ["api", "audit", "authenticator"]
  cloudwatch_log_group_retention_in_days = var.log_retention_days

  enable_irsa = true

  addons = {
    coredns    = {}
    kube-proxy = {}
    vpc-cni = {
      before_compute = true
    }
    aws-ebs-csi-driver = {
      service_account_role_arn = module.ebs_csi_irsa[0].arn
    }
  }

  eks_managed_node_groups = {
    default = {
      ami_type       = var.node_ami_type
      instance_types = var.node_instance_types
      min_size       = var.node_min_size
      max_size       = var.node_max_size
      desired_size   = var.node_desired_size
      labels = {
        "agent-governance/pool" = "default"
      }
    }
  }

  tags = local.tags
}

module "ebs_csi_irsa" {
  source  = "terraform-aws-modules/iam/aws//modules/iam-role-for-service-accounts"
  version = "~> 6.2"
  count   = var.enabled ? 1 : 0

  name                  = "${var.cluster_name}-ebs-csi"
  attach_ebs_csi_policy = true
  oidc_providers = {
    this = {
      provider_arn               = module.eks[0].oidc_provider_arn
      namespace_service_accounts = ["kube-system:ebs-csi-controller-sa"]
    }
  }
  tags = local.tags
}

module "lb_controller_irsa" {
  source  = "terraform-aws-modules/iam/aws//modules/iam-role-for-service-accounts"
  version = "~> 6.2"
  count   = var.enabled ? 1 : 0

  name                                   = "${var.cluster_name}-aws-lbc"
  attach_load_balancer_controller_policy = true
  oidc_providers = {
    this = {
      provider_arn               = module.eks[0].oidc_provider_arn
      namespace_service_accounts = ["kube-system:aws-load-balancer-controller"]
    }
  }
  tags = local.tags
}
