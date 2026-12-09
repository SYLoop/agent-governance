variable "environment" {
  description = "dev or prod. One Auth0 tenant per environment."
  type        = string

  validation {
    condition     = contains(["dev", "prod"], var.environment)
    error_message = "environment must be dev or prod."
  }
}

variable "api_identifier" {
  description = "Audience of the control-plane API. The control plane and federation edge set AUTH_AUDIENCE to this value."
  type        = string

  validation {
    condition     = startswith(var.api_identifier, "https://")
    error_message = "api_identifier must be an https:// URI."
  }
}

variable "console_base_url" {
  description = "Public base URL of the console, without a trailing slash."
  type        = string

  validation {
    condition     = can(regex("^https://[^/]+$", var.console_base_url)) || can(regex("^http://localhost(:[0-9]+)?$", var.console_base_url))
    error_message = "console_base_url must be https://host (or http://localhost for dev) with no path."
  }
}

variable "access_token_lifetime_seconds" {
  description = "Access token lifetime. The design fixes this at 15 minutes."
  type        = number
  default     = 900

  validation {
    condition     = var.access_token_lifetime_seconds >= 300 && var.access_token_lifetime_seconds <= 3600
    error_message = "Access tokens live between 5 and 60 minutes."
  }
}

variable "m2m_clients" {
  description = "Machine-to-machine clients keyed by name. tenant_id is the product tenant the client acts for; roles are product roles (service for agents)."
  type = map(object({
    description = string
    tenant_id   = string
    roles       = list(string)
  }))
  default = {}

  validation {
    condition = alltrue([
      for c in values(var.m2m_clients) :
      can(regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", c.tenant_id)) &&
      length(c.roles) > 0 &&
      alltrue([for r in c.roles : contains(["admin", "approver", "viewer", "auditor", "service"], r)])
    ])
    error_message = "Each M2M client needs a product tenant UUID and at least one known role."
  }
}
