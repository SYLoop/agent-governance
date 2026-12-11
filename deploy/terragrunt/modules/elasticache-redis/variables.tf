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
  description = "Private subnet ids for the cache subnet group."
  type        = list(string)

  validation {
    condition     = length(var.subnet_ids) >= 2
    error_message = "Redis needs at least two subnets."
  }
}

variable "azs" {
  description = "Availability zones, in the same order as the network unit. node_count cannot exceed this list."
  type        = list(string)

  validation {
    condition     = length(var.azs) >= 2
    error_message = "Provide at least two availability zones."
  }
}

variable "security_group_id" {
  description = "Security group that allows Redis only from the control plane."
  type        = string
}

variable "kms_key_arn" {
  description = "Customer managed key for at-rest encryption and the auth-token secret."
  type        = string
}

variable "node_type" {
  description = "Cache node type."
  type        = string
}

variable "node_count" {
  description = "Number of cache nodes. Two or more enables Multi-AZ and automatic failover."
  type        = number

  validation {
    condition     = var.node_count >= 1 && var.node_count <= length(var.azs)
    error_message = "node_count must be at least 1 and must not exceed the number of availability zones."
  }
}

variable "snapshot_retention_days" {
  description = "Snapshot retention. At least one day."
  type        = number

  validation {
    condition     = var.snapshot_retention_days >= 1
    error_message = "snapshot_retention_days must be at least 1."
  }
}

variable "engine_version" {
  description = "Redis engine version."
  type        = string
  default     = "7.1"
}

variable "ephemeral" {
  description = "Lab run that is destroyed the same day: no deletion protection, no final snapshot, shortest recovery windows. Never set for prod."
  type        = bool
  default     = false
}
