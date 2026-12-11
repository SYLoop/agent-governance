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

variable "vpc_id" {
  description = "VPC that owns these security groups."
  type        = string
}

variable "vpc_cidr" {
  description = "VPC CIDR. DNS egress is limited to this block."
  type        = string

  validation {
    condition     = var.vpc_cidr != "0.0.0.0/0" && can(cidrhost(var.vpc_cidr, 0))
    error_message = "vpc_cidr must be a specific IPv4 block."
  }
}

variable "endpoint_security_group_id" {
  description = "Security group on the interface VPC endpoints. The control plane opens 443 to it."
  type        = string
}

variable "alb_ingress_cidrs" {
  description = "IPv4 CIDRs allowed to reach the load balancer on 443. Empty means the load balancer has no ingress. 0.0.0.0/0 is rejected."
  type        = list(string)
  default     = []

  validation {
    condition = alltrue([
      for cidr in var.alb_ingress_cidrs :
      cidr != "0.0.0.0/0" && cidr != "::/0" && can(cidrhost(cidr, 0))
    ])
    error_message = "alb_ingress_cidrs must be specific IPv4 blocks. Do not open 443 to the internet."
  }
}

variable "data_client_security_group_ids" {
  description = "Extra security groups allowed to reach PostgreSQL and Redis, e.g. the EKS node group (pods use the node security group)."
  type        = list(string)
  default     = []
}
