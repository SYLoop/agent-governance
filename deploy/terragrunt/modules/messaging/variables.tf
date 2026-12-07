variable "name_prefix" {
  description = "Short lowercase prefix for topic and queue names. Terragrunt sets this from env.hcl. It is not an account id."
  type        = string

  validation {
    condition     = length(var.name_prefix) <= 40 && can(regex("^[a-z][a-z0-9-]*$", var.name_prefix))
    error_message = "name_prefix must start with a letter, use only lowercase letters, digits, and hyphens, and be at most 40 characters."
  }
}

variable "tags" {
  description = "Tags WP1c will apply to topics and queues."
  type        = map(string)
  default     = {}
}

variable "enabled" {
  description = "WP1c sets this when it adds SNS and SQS. WP1a rejects true."
  type        = bool
  default     = false

  validation {
    condition     = var.enabled == false
    error_message = "WP1c owns SNS, SQS, and the NATS wiring. Leave enabled false."
  }
}

variable "kms_key_arn" {
  description = "Key WP1c will use to encrypt topics and queues."
  type        = string
  default     = ""
}

variable "audit_topic_name" {
  description = "SNS topic for audit-event buffering. Empty uses name_prefix."
  type        = string
  default     = ""
}

variable "alert_topic_name" {
  description = "SNS topic for budget and danger alerts. Empty uses name_prefix."
  type        = string
  default     = ""
}

variable "audit_queue_name" {
  description = "SQS queue for the audit pipeline. Empty uses name_prefix."
  type        = string
  default     = ""
}

variable "audit_dlq_name" {
  description = "Dead-letter queue for the audit pipeline. Empty uses name_prefix."
  type        = string
  default     = ""
}

variable "nats_subject_prefix" {
  description = "Prefix for in-cluster NATS subjects. NATS stays in the cluster. WP1c owns that deployment."
  type        = string
  default     = "agent-governance"
}
