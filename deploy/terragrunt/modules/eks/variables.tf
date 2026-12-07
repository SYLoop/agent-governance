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
  description = "WP1b sets this when it adds the cluster resources. WP1a rejects true."
  type        = bool
  default     = false

  validation {
    condition     = var.enabled == false
    error_message = "WP1a does not create the EKS cluster. Leave enabled false until WP1b."
  }
}

variable "endpoint_public_access" {
  description = "Requested public access for the Kubernetes API. WP1a rejects true."
  type        = bool
  default     = false

  validation {
    condition     = var.endpoint_public_access == false
    error_message = "WP1a does not expose the Kubernetes API. Leave endpoint_public_access false until WP1b."
  }
}

variable "endpoint_private_access" {
  description = "Requested private access for the Kubernetes API. WP1b should keep this true."
  type        = bool
  default     = true
}

variable "node_instance_types" {
  description = "Instance types WP1b will use for the managed node group."
  type        = list(string)
  default     = ["t4g.small"]
}
