locals {
  environment                          = "prod"
  region                               = "us-east-1"
  name_prefix                          = "ag-prod"
  vpc_cidr                             = "10.30.0.0/16"
  azs                                  = ["us-east-1a", "us-east-1b", "us-east-1c"]
  enable_nat_gateway                   = false
  single_nat_gateway                   = false
  log_retention_days                   = 90
  rds_instance_class                   = "db.t4g.small"
  rds_multi_az                         = true
  rds_allocated_storage                = 50
  rds_engine_version                   = "16.8"
  backup_retention_days                = 14
  redis_node_type                      = "cache.t4g.small"
  redis_node_count                     = 2
  redis_engine_version                 = "7.1"
  kubernetes_version                   = "1.32"
  namespace                            = "agent-governance"
  gateway_dns_names                    = "localhost,gateway"
  image_registry                       = "ecr-placeholder.dkr.ecr.us-east-1.amazonaws.com/agent-governance"
  image_tag                            = "latest"
  messaging_max_receive_count          = 5
  messaging_visibility_timeout_seconds = 60
  messaging_retention_seconds          = 1209600
  messaging_dlq_retention_seconds      = 1209600
}
