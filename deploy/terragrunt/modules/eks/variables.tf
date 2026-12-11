variable "name_prefix" {
  description = "Short lowercase prefix for resource names. Terragrunt sets this from env.hcl. It is not an account id."
  type        = string

  validation {
    condition     = length(var.name_prefix) <= 40 && can(regex("^[a-z][a-z0-9-]*$", var.name_prefix))
    error_message = "name_prefix must start with a letter, use only lowercase letters, digits, and hyphens, and be at most 40 characters."
  }
}

variable "tags" {
  description = "Tags WP1b will apply to the cluster. Stored on the interface so the live unit can pass them through."
  type        = map(string)
  default     = {}
}

variable "cluster_name" {
  description = "EKS cluster name WP1b will create."
  type        = string
}

variable "kubernetes_version" {
  description = "Kubernetes version WP1b will request."
  type        = string
  default     = "1.32"
}

variable "vpc_id" {
  description = "VPC for the cluster."
  type        = string
}

variable "private_subnet_ids" {
  description = "Private subnets for the managed node group."
  type        = list(string)
}

variable "public_subnet_ids" {
  description = "Public subnets for a load balancer. The API itself stays private."
  type        = list(string)
}

variable "enabled" {
  description = "Create the cluster. false = no AWS resources and empty outputs (the WP1a plan-only shape)."
  type        = bool
  default     = false
}

variable "endpoint_public_access" {
  description = "Public access to the Kubernetes API, limited to endpoint_public_access_cidrs."
  type        = bool
  default     = false
}

variable "endpoint_public_access_cidrs" {
  description = "CIDRs allowed on the public API endpoint. Required (no 0.0.0.0/0) when endpoint_public_access is true."
  type        = list(string)
  default     = []

  validation {
    condition     = !contains(var.endpoint_public_access_cidrs, "0.0.0.0/0")
    error_message = "The public API endpoint must not be open to 0.0.0.0/0."
  }
}

variable "kms_key_arn" {
  description = "KMS key for Secrets envelope encryption (the kms unit). Empty = the EKS module creates its own key."
  type        = string
  default     = ""
}

variable "log_retention_days" {
  description = "Retention for the control-plane log group."
  type        = number
  default     = 30
}

variable "node_ami_type" {
  description = "Managed node group AMI type. Must match the instance architecture."
  type        = string
  default     = "AL2023_x86_64_STANDARD"
}

variable "node_min_size" {
  type    = number
  default = 2
}

variable "node_max_size" {
  type    = number
  default = 3
}

variable "node_desired_size" {
  type    = number
  default = 2
}

variable "endpoint_private_access" {
  description = "Requested private access for the Kubernetes API. WP1b should keep this true."
  type        = bool
  default     = true
}

variable "node_instance_types" {
  description = "Instance types WP1b will use for the managed node group."
  type        = list(string)
  default     = ["t3.medium"]
}
