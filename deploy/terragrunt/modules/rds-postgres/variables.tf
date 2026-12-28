variable "name_prefix" {
  description = "Short lowercase prefix for resource names. Terragrunt sets this from env.hcl. It is not an account id."
  type        = string

  validation {
    condition     = length(var.name_prefix) <= 40 && can(regex("^[a-z][a-z0-9-]*$", var.name_prefix))
    error_message = "name_prefix must start with a letter, use only lowercase letters, digits, and hyphens, and be at most 40 characters."
  }
}

variable "tags" {
  description = "Extra tags merged onto resources. Provider default_tags already carry the product and the environment."
  type        = map(string)
  default     = {}
}

variable "subnet_ids" {
  description = "Private subnet ids for the DB subnet group. At least two, in different availability zones."
  type        = list(string)

  validation {
    condition     = length(var.subnet_ids) >= 2
    error_message = "RDS needs at least two subnets."
  }
}

variable "security_group_id" {
  description = "Security group that allows PostgreSQL only from the control plane."
  type        = string
}

variable "kms_key_arn" {
  description = "Customer managed key for storage, Performance Insights, the master secret, and the app secret."
  type        = string
}

variable "instance_class" {
  description = "RDS instance class. dev uses a small class. prod uses a larger one."
  type        = string
}

variable "multi_az" {
  description = "Run a synchronous standby. prod sets this true."
  type        = bool
}

variable "allocated_storage" {
  description = "Initial storage in GiB. gp3 autoscaling can grow it up to max_allocated_storage."
  type        = number

  validation {
    condition     = var.allocated_storage >= 20
    error_message = "allocated_storage must be at least 20 GiB."
  }
}

variable "max_allocated_storage" {
  description = "Upper bound for storage autoscaling, in GiB."
  type        = number
  default     = 100
}

variable "backup_retention_days" {
  description = "Automated backup retention. At least 7 days."
  type        = number

  validation {
    condition     = var.backup_retention_days >= 7
    error_message = "backup_retention_days must be at least 7."
  }
}

variable "engine_version" {
  description = "PostgreSQL engine version. The control plane is tested on PostgreSQL 16."
  type        = string
  default     = "16.8"
}

variable "database_name" {
  description = "Database name. Matches the Helm chart default."
  type        = string
  default     = "governance"
}

variable "username" {
  description = "Master username. RDS stores this password in a managed secret. This module does not output the password."
  type        = string
  default     = "governance"
}

variable "app_username" {
  description = "Non-superuser role the API connects as. Creating the role is a SQL step in the WP1b runbook. This module only stores the password."
  type        = string
  default     = "governance_app"
}

variable "ephemeral" {
  description = "Lab run that is destroyed the same day: no deletion protection, no final snapshot, shortest recovery windows. Never set for prod."
  type        = bool
  default     = false
}
