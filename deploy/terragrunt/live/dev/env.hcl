locals {
  environment = "dev"
  # The region, NAT, cluster switch, API CIDRs and registry can be set from
  # the environment for a lab run, so no account id or operator IP is
  # committed (TG_REGION, TG_ENABLE_NAT, TG_EKS_ENABLED, TG_EKS_PUBLIC_CIDRS,
  # TG_IMAGE_REGISTRY, TG_EPHEMERAL). Defaults keep the plan-only shape.
  region                = get_env("TG_REGION", "us-east-1")
  name_prefix           = "ag-dev"
  vpc_cidr              = "10.20.0.0/16"
  azs                   = ["${get_env("TG_REGION", "us-east-1")}a", "${get_env("TG_REGION", "us-east-1")}b"]
  enable_nat_gateway    = get_env("TG_ENABLE_NAT", "false") == "true"
  single_nat_gateway    = true
  log_retention_days    = 30
  rds_instance_class    = "db.t4g.micro"
  rds_multi_az          = false
  rds_allocated_storage = 20
  rds_engine_version    = "16.16"
  backup_retention_days = 7
  redis_node_type       = "cache.t4g.micro"
  redis_node_count      = 1
  redis_engine_version  = "7.1"
  # 1.32 is in EKS extended support (6x the control-plane hourly price).
  kubernetes_version                   = "1.36"
  namespace                            = "agent-governance"
  gateway_dns_names                    = "localhost,gateway"
  image_registry                       = get_env("TG_IMAGE_REGISTRY", "ecr-placeholder.dkr.ecr.us-east-1.amazonaws.com/agent-governance")
  image_tag                            = "latest"
  messaging_max_receive_count          = 3
  messaging_visibility_timeout_seconds = 30
  messaging_retention_seconds          = 345600
  messaging_dlq_retention_seconds      = 1209600
  ephemeral                            = get_env("TG_EPHEMERAL", "false") == "true"
  eks_enabled                          = get_env("TG_EKS_ENABLED", "false") == "true"
  eks_public_access_cidrs              = jsondecode(get_env("TG_EKS_PUBLIC_CIDRS", "[]"))

  # Auth0 (deploy/terragrunt/modules/auth0). Dev tenant created 2026-12-09.
  # M2M clients are added per docs/auth-migration.md.
  auth0_domain         = "dev-q7pl11xaw2kn55eo.us.auth0.com"
  auth0_api_identifier = "https://api.dev.agent-governance.example"
  console_base_url     = "http://localhost:8090"
  auth0_m2m_clients = {
    # First migrated client (docs/auth-migration.md). tenant_id is the product
    # tenant created on the dev control plane for the Auth0 drill.
    endpoint-agent = {
      description = "Endpoint agent (service role)"
      tenant_id   = "873f8246-704a-49ac-aaef-7609f4808dae"
      roles       = ["service"]
    }
  }
}
