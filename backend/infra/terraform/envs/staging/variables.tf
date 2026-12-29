variable "name" {
  description = "Prefix for resource names."
  type        = string
  default     = "travelbuddy-staging"
}

variable "create_github_oidc_provider" {
  description = "false if production shares this AWS account and created the GitHub OIDC provider first."
  type        = bool
  default     = true
}

variable "github_repo" {
  description = "owner/repo allowed to deploy through GitHub Actions OIDC, e.g. GPREETHAMSAXON/TravelBuddy."
  type        = string
}

variable "acm_certificate_arn" {
  description = "ACM certificate (in ap-south-1) for the staging API hostname, e.g. api.staging.example.com."
  type        = string
}

variable "api_public_url" {
  description = "Public HTTPS URL of the staging API (the ACM certificate's hostname), e.g. https://api.staging.example.com. DigiLocker returns users here."
  type        = string
  validation {
    condition     = startswith(var.api_public_url, "https://")
    error_message = "api_public_url must start with https://."
  }
}

variable "vpc_cidr" {
  type    = string
  default = "10.20.0.0/16"
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.medium"
}

variable "db_multi_az" {
  description = "Standby replica in a second AZ. false saves cost in staging; production sets true."
  type        = bool
  default     = false
}

variable "cache_node_type" {
  type    = string
  default = "cache.t4g.micro"
}

variable "api_desired_count" {
  type    = number
  default = 2
}

variable "api_cpu" {
  description = "For the whole API task: the API and the AI sidecar."
  type        = number
  default     = 1024
}

variable "api_memory" {
  description = "For the whole API task: the API and the AI sidecar."
  type        = number
  default     = 2048
}

variable "api_image_tag" {
  description = "Image tag used only for the first apply. CI deploys new task definition revisions afterwards."
  type        = string
  default     = "bootstrap"
}

variable "google_client_ids" {
  description = "OAuth client IDs (Android, iOS, web) accepted for Google sign-in. Empty disables it."
  type        = list(string)
  default     = []
}

variable "terms_version" {
  type    = string
  default = "2026-12-01"
}

variable "privacy_version" {
  type    = string
  default = "2026-12-01"
}

variable "push_provider" {
  description = "\"log\" writes pushes to the log; \"fcm\" sends them through Firebase (needs FCM_CREDENTIALS_JSON in the app secret)."
  type        = string
  default     = "log"
  validation {
    condition     = contains(["log", "fcm"], var.push_provider)
    error_message = "push_provider must be log or fcm."
  }
}

variable "razorpay_key_id" {
  description = "Razorpay test-mode key ID (rzp_test_...). Its secret and the webhook secret live in the app secret."
  type        = string
  validation {
    condition     = startswith(var.razorpay_key_id, "rzp_test_")
    error_message = "staging takes only Razorpay test keys (rzp_test_...)."
  }
}

variable "commission_percent" {
  description = "Platform share of each trip, in percent."
  type        = number
  default     = 15
}

variable "sos_sms_provider" {
  description = "\"log\" writes SOS SMS to the log; \"msg91\" sends them (needs MSG91_AUTH_KEY in the app secret and the template IDs)."
  type        = string
  default     = "log"
  validation {
    condition     = contains(["log", "msg91"], var.sos_sms_provider)
    error_message = "sos_sms_provider must be log or msg91."
  }
}

variable "msg91_sos_template_id" {
  description = "DLT-registered MSG91 template for the SOS alert (variables name, link)."
  type        = string
  default     = ""
}

variable "msg91_sos_all_clear_template_id" {
  description = "DLT-registered MSG91 template for the all-clear (variable name)."
  type        = string
  default     = ""
}

variable "llm_provider" {
  description = "Assistant model: \"scripted\" (no key, grounded but basic), \"anthropic\" (needs ANTHROPIC_API_KEY in the app secret) or \"openai\"."
  type        = string
  default     = "scripted"
  validation {
    condition     = contains(["scripted", "anthropic", "openai"], var.llm_provider)
    error_message = "llm_provider must be scripted, anthropic or openai."
  }
}

variable "llm_model" {
  description = "Model ID for the chosen provider."
  type        = string
  default     = "claude-haiku-5-5"
}

variable "embed_provider" {
  description = "Retrieval embeddings: \"hash\" (no key, weak), \"voyage\" (needs VOYAGE_API_KEY) or \"openai\"."
  type        = string
  default     = "hash"
  validation {
    condition     = contains(["hash", "voyage", "openai"], var.embed_provider)
    error_message = "embed_provider must be hash, voyage or openai."
  }
}

variable "waf_enabled" {
  description = "WAF in front of staging too (managed rules + per-IP rate). Useful before the load test and pen test."
  type        = bool
  default     = false
}

variable "waf_rate_exempt_cidrs" {
  description = "The load-test machine's address (x.x.x.x/32), exempt from the WAF rate rule."
  type        = list(string)
  default     = []
}

variable "alarm_emails" {
  description = "Set to receive staging alarms too (turns alarms on)."
  type        = list(string)
  default     = []
}

variable "admin_console_domain" {
  description = "Admin console hostname, e.g. admin.staging.example.com. Empty: the CloudFront domain."
  type        = string
  default     = ""
}

variable "admin_console_certificate_arn" {
  description = "ACM certificate (us-east-1) for admin_console_domain."
  type        = string
  default     = ""
}

variable "admin_console_web_acl_arn" {
  description = "Optional CloudFront WAF web ACL for the console (e.g. office IPs only)."
  type        = string
  default     = ""
}
