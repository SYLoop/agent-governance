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

variable "description" {
  description = "Human-readable key description. Defaults to the control-plane data key."
  type        = string
  default     = ""
}

variable "ephemeral" {
  description = "Lab run that is destroyed the same day: no deletion protection, no final snapshot, shortest recovery windows. Never set for prod."
  type        = bool
  default     = false
}
