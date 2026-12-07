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

variable "oidc_provider_arn" {
  description = "EKS OIDC provider ARN from WP1b. Empty until that provider exists, and then this module creates no roles."
  type        = string
  default     = ""
}

variable "oidc_provider_url" {
  description = "EKS OIDC provider URL without the https scheme. Used in the IRSA trust condition. Empty until WP1b."
  type        = string
  default     = ""
}

variable "namespace" {
  description = "Kubernetes namespace for the control-plane service accounts."
  type        = string
  default     = "agent-governance"
}

variable "service_accounts" {
  description = "Service accounts that receive IRSA roles once the OIDC provider exists."
  type        = list(string)
  default     = ["api", "gateway", "console"]
}

variable "secret_arns" {
  description = "Secrets Manager ARNs the roles may read. Passwords are not included, only ARNs."
  type        = list(string)
  default     = []
}

variable "kms_key_arn" {
  description = "Key the roles may decrypt. Required when oidc_provider_arn is set."
  type        = string
  default     = ""
}
