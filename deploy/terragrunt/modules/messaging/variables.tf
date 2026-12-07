variable "name_prefix" {
  description = "Short lowercase prefix for topic and queue names. Terragrunt sets this from env.hcl. It is not an account id."
  type        = string

  validation {
    condition     = length(var.name_prefix) <= 40 && can(regex("^[a-z][a-z0-9-]*$", var.name_prefix))
    error_message = "name_prefix must start with a letter, use only lowercase letters, digits, and hyphens, and be at most 40 characters."
  }
}

variable "tags" {
  description = "Tags applied to topics, queues, and policies."
  type        = map(string)
  default     = {}
}

variable "kms_key_arn" {
  description = "Customer managed key from the kms module. Topics and queues encrypt with this key."
  type        = string

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:kms:[a-z0-9-]+:[^:]+:key/.+", var.kms_key_arn))
    error_message = "kms_key_arn must be a KMS key ARN from the kms module."
  }
}

variable "audit_topic_name" {
  description = "SNS FIFO topic for audit-event buffering. Empty uses name_prefix. The .fifo suffix is added when missing."
  type        = string
  default     = ""
}

variable "alert_topic_name" {
  description = "SNS FIFO topic for budget and danger alerts. Empty uses name_prefix. The .fifo suffix is added when missing."
  type        = string
  default     = ""
}

variable "audit_queue_name" {
  description = "SQS FIFO queue for the audit pipeline. Empty uses name_prefix. The .fifo suffix is added when missing."
  type        = string
  default     = ""
}

variable "audit_dlq_name" {
  description = "Dead-letter queue for the audit pipeline. Empty uses name_prefix. The .fifo suffix is added when missing."
  type        = string
  default     = ""
}

variable "alert_queue_name" {
  description = "SQS FIFO queue for the alert pipeline. Empty uses name_prefix. The .fifo suffix is added when missing."
  type        = string
  default     = ""
}

variable "alert_dlq_name" {
  description = "Dead-letter queue for the alert pipeline. Empty uses name_prefix. The .fifo suffix is added when missing."
  type        = string
  default     = ""
}

variable "max_receive_count" {
  description = "Times a message is delivered before the redrive policy moves it to the dead-letter queue. Terragrunt sets this from env.hcl."
  type        = number
  default     = 5

  validation {
    condition     = var.max_receive_count >= 1 && var.max_receive_count <= 1000
    error_message = "max_receive_count must be from 1 to 1000."
  }
}

variable "visibility_timeout_seconds" {
  description = "How long a received message stays invisible. Terragrunt sets this from env.hcl."
  type        = number
  default     = 30

  validation {
    condition     = var.visibility_timeout_seconds >= 0 && var.visibility_timeout_seconds <= 43200
    error_message = "visibility_timeout_seconds must be from 0 to 43200."
  }
}

variable "message_retention_seconds" {
  description = "How long the source queues keep a message. Terragrunt sets this from env.hcl."
  type        = number
  default     = 345600

  validation {
    condition     = var.message_retention_seconds >= 60 && var.message_retention_seconds <= 1209600
    error_message = "message_retention_seconds must be from 60 to 1209600."
  }
}

variable "dlq_message_retention_seconds" {
  description = "How long a dead-letter queue keeps a message. Terragrunt sets this from env.hcl."
  type        = number
  default     = 1209600

  validation {
    condition     = var.dlq_message_retention_seconds >= 60 && var.dlq_message_retention_seconds <= 1209600
    error_message = "dlq_message_retention_seconds must be from 60 to 1209600."
  }
}

variable "nats_subject_prefix" {
  description = "Prefix for in-cluster NATS subjects. NATS stays in the cluster."
  type        = string
  default     = "agent-governance"

  validation {
    condition     = can(regex("^[a-z][a-z0-9.-]*$", var.nats_subject_prefix))
    error_message = "nats_subject_prefix must start with a letter and use only lowercase letters, digits, dots, and hyphens."
  }
}
