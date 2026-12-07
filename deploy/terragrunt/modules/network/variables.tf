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

variable "region" {
  description = "Region for VPC endpoint service names. The provider region is set by Terragrunt and must match."
  type        = string

  validation {
    condition     = can(regex("^[a-z]{2}-[a-z]+-[0-9]$", var.region))
    error_message = "region must look like a commercial AWS region name."
  }
}

variable "cidr_block" {
  description = "IPv4 CIDR for the VPC. Public subnets are only for a future load balancer. Private subnets hold the data stores."
  type        = string

  validation {
    condition     = var.cidr_block != "0.0.0.0/0" && can(cidrhost(var.cidr_block, 0))
    error_message = "cidr_block must be a specific IPv4 block."
  }
}

variable "azs" {
  description = "Availability zones. RDS needs at least two, so the VPC is built with at least two."
  type        = list(string)

  validation {
    condition     = length(var.azs) >= 2 && length(var.azs) <= 6
    error_message = "Provide between two and six availability zones."
  }
}

variable "kms_key_arn" {
  description = "Customer managed key that encrypts the VPC flow log group."
  type        = string
}

variable "log_retention_days" {
  description = "Retention for the VPC flow log group."
  type        = number

  validation {
    condition     = var.log_retention_days >= 30
    error_message = "Flow logs must be kept for at least 30 days."
  }
}

variable "enable_nat_gateway" {
  description = "Create a NAT gateway and a default route from private subnets. WP1a leaves this false. Private subnets reach AWS APIs through VPC endpoints, so they have no route to the internet."
  type        = bool
  default     = false
}

variable "single_nat_gateway" {
  description = "Use one NAT gateway for every private subnet when enable_nat_gateway is true. Ignored while NAT is disabled."
  type        = bool
  default     = true
}
