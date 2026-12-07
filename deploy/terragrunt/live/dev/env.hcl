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
}
