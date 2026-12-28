variable "name_prefix" {
  description = "Short lowercase prefix for the state key and table. This unit is the bootstrap, so it does not read env.hcl."
  type        = string

  validation {
    condition     = length(var.name_prefix) <= 40 && can(regex("^[a-z][a-z0-9-]*$", var.name_prefix))
    error_message = "name_prefix must start with a letter, use only lowercase letters, digits, and hyphens, and be at most 40 characters."
  }
}

variable "tags" {
  description = "Extra tags merged onto resources."
  type        = map(string)
  default     = {}
}

variable "bucket_name" {
  description = "Globally unique name for the state bucket. Set TG_STATE_BUCKET. Do not embed an account id."
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9.-]{1,56}[a-z0-9]$", var.bucket_name)) && !can(regex("[0-9]{12}", var.bucket_name))
    error_message = "bucket_name must be a DNS-style name of at most 58 characters and must not contain an account id."
  }
}

variable "lock_table_name" {
  description = "DynamoDB table used as the OpenTofu lock. The hash key is LockID, which the S3 backend requires."
  type        = string

  validation {
    condition     = can(regex("^[a-zA-Z0-9_.-]{3,255}$", var.lock_table_name)) && !can(regex("[0-9]{12}", var.lock_table_name))
    error_message = "lock_table_name must be a DynamoDB table name and must not contain an account id."
  }
}

variable "ephemeral" {
  description = "Lab run that is destroyed the same day: no deletion protection, no final snapshot, shortest recovery windows. Never set for prod."
  type        = bool
  default     = false
}
