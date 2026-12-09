locals {
  environment                          = "dev"
  region                               = "us-east-1"
  name_prefix                          = "ag-dev"
  vpc_cidr                             = "10.20.0.0/16"
  azs                                  = ["us-east-1a", "us-east-1b"]
  enable_nat_gateway                   = false
  single_nat_gateway                   = true
  log_retention_days                   = 30
  rds_instance_class                   = "db.t4g.micro"
  rds_multi_az                         = false
  rds_allocated_storage                = 20
  rds_engine_version                   = "16.8"
  backup_retention_days                = 7
  redis_node_type                      = "cache.t4g.micro"
  redis_node_count                     = 1
  redis_engine_version                 = "7.1"
  kubernetes_version                   = "1.32"
  namespace                            = "agent-governance"
  gateway_dns_names                    = "localhost,gateway"
  image_registry                       = "ecr-placeholder.dkr.ecr.us-east-1.amazonaws.com/agent-governance"
  image_tag                            = "latest"
  messaging_max_receive_count          = 3
  messaging_visibility_timeout_seconds = 30
  messaging_retention_seconds          = 345600
  messaging_dlq_retention_seconds      = 1209600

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
