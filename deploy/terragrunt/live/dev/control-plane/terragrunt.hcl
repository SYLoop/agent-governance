include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../modules/control-plane"
}

locals {
  env = read_terragrunt_config(find_in_parent_folders("env.hcl")).locals
}

dependency "rds" {
  config_path = "../rds-postgres"

  mock_outputs = {
    address           = "postgres.mock"
    port              = 5432
    database_name     = "governance"
    username          = "governance"
    app_username      = "governance_app"
    master_secret_arn = ""
    app_secret_arn    = "arn:aws:secretsmanager:us-east-1:aws:secret:app"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "redis" {
  config_path = "../elasticache-redis"

  mock_outputs = {
    primary_endpoint_address = "redis.mock"
    port                     = 6379
    secret_arn               = "arn:aws:secretsmanager:us-east-1:aws:secret:redis"
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "eks" {
  config_path = "../eks"

  mock_outputs = {
    cluster_name = "ag-mock"
    implemented  = false
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "iam" {
  config_path = "../iam"

  mock_outputs = {
    role_arns   = {}
    implemented = false
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

dependency "messaging" {
  config_path = "../messaging"

  mock_outputs = {
    implemented        = false
    audit_topic_arn    = ""
    alert_topic_arn    = ""
    audit_queue_url    = ""
    audit_dlq_arn      = ""
    alert_queue_url    = ""
    alert_dlq_arn      = ""
    publish_policy_arn = ""
    consume_policy_arn = ""
    nats_subjects = {
      kill     = "agent-governance.kill"
      approval = "agent-governance.approval"
      audit    = "agent-governance.audit"
      alert    = "agent-governance.alert"
    }
  }
  mock_outputs_allowed_terraform_commands = ["validate", "plan"]
}

inputs = {
  chart_path        = "deploy/helm/agent-governance"
  image_registry    = local.env.image_registry
  image_tag         = local.env.image_tag
  gateway_dns_names = local.env.gateway_dns_names
  cluster_name      = dependency.eks.outputs.cluster_name
  eks_implemented   = dependency.eks.outputs.implemented
  iam_implemented   = dependency.iam.outputs.implemented
  irsa_role_arns    = dependency.iam.outputs.role_arns
  postgres = {
    host                 = dependency.rds.outputs.address
    port                 = dependency.rds.outputs.port
    database             = dependency.rds.outputs.database_name
    username             = dependency.rds.outputs.username
    app_username         = dependency.rds.outputs.app_username
    master_secret_arn    = dependency.rds.outputs.master_secret_arn
    app_secret_arn       = dependency.rds.outputs.app_secret_arn
    existing_secret_name = "${local.env.name_prefix}-db"
  }
  redis = {
    host       = dependency.redis.outputs.primary_endpoint_address
    port       = dependency.redis.outputs.port
    secret_arn = dependency.redis.outputs.secret_arn
  }
  messaging = {
    implemented        = dependency.messaging.outputs.implemented
    audit_topic_arn    = dependency.messaging.outputs.audit_topic_arn
    alert_topic_arn    = dependency.messaging.outputs.alert_topic_arn
    audit_queue_url    = dependency.messaging.outputs.audit_queue_url
    audit_dlq_arn      = dependency.messaging.outputs.audit_dlq_arn
    alert_queue_url    = dependency.messaging.outputs.alert_queue_url
    alert_dlq_arn      = dependency.messaging.outputs.alert_dlq_arn
    publish_policy_arn = dependency.messaging.outputs.publish_policy_arn
    consume_policy_arn = dependency.messaging.outputs.consume_policy_arn
    nats_subjects      = dependency.messaging.outputs.nats_subjects
  }
}
