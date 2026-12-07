variable "name_prefix" {
  description = "Helm release name. Terragrunt sets this from env.hcl. It is not an account id."
  type        = string

  validation {
    condition     = length(var.name_prefix) <= 40 && can(regex("^[a-z][a-z0-9-]*$", var.name_prefix))
    error_message = "name_prefix must start with a letter, use only lowercase letters, digits, and hyphens, and be at most 40 characters."
  }
}

variable "tags" {
  description = "Tags forwarded to the chart contract. The chart does not read them."
  type        = map(string)
  default     = {}
}

variable "chart_path" {
  description = "Path to the Helm chart, relative to the repository root."
  type        = string
  default     = "deploy/helm/agent-governance"
}

variable "image_registry" {
  description = "Registry for the control-plane images. WP1b replaces the placeholder with the account ECR registry after login. Do not put an account id here."
  type        = string
}

variable "image_tag" {
  description = "Image tag. WP1b should set the git SHA. latest is only the chart default."
  type        = string
}

variable "gateway_dns_names" {
  description = "DNS names on the gateway certificate. Comma-separated, matching the Helm value."
  type        = string
}

variable "cluster_name" {
  description = "Requested EKS cluster name from the eks unit."
  type        = string
}

variable "eks_implemented" {
  description = "True only when WP1b has created the cluster. The live stack passes the eks output, which is false in WP1a."
  type        = bool
}

variable "iam_implemented" {
  description = "True when IRSA roles exist."
  type        = bool
}

variable "irsa_role_arns" {
  description = "IRSA role ARNs keyed by service account. Empty until WP1b."
  type        = map(string)
  default     = {}
}

variable "postgres" {
  description = "RDS connection data. Do not pass a password or a DSN."
  type = object({
    host                 = string
    port                 = number
    database             = string
    username             = string
    app_username         = string
    master_secret_arn    = string
    app_secret_arn       = string
    existing_secret_name = string
  })

  validation {
    condition     = !strcontains(var.postgres.host, "://") && !strcontains(var.postgres.host, "@")
    error_message = "postgres.host must be a hostname, not a URL or a DSN."
  }
}

variable "redis" {
  description = "ElastiCache connection data. Do not pass the AUTH token."
  type = object({
    host       = string
    port       = number
    secret_arn = string
  })

  validation {
    condition     = !strcontains(var.redis.host, "://") && !strcontains(var.redis.host, "@")
    error_message = "redis.host must be a hostname, not a URL."
  }
}

variable "messaging" {
  description = "SNS/SQS contract from the messaging unit, plus the NATS subject map. Passwords are not part of this object."
  type = object({
    implemented        = bool
    audit_topic_arn    = string
    alert_topic_arn    = string
    audit_queue_url    = string
    audit_dlq_arn      = string
    alert_queue_url    = string
    alert_dlq_arn      = string
    publish_policy_arn = string
    consume_policy_arn = string
    nats_subjects = object({
      kill     = string
      approval = string
      audit    = string
      alert    = string
    })
  })
}
