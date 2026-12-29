variable "environment" {
  description = "staging or production. Becomes APP_ENV, and the GitHub environment allowed to deploy."
  type        = string
  validation {
    condition     = contains(["staging", "production"], var.environment)
    error_message = "environment must be staging or production."
  }
}

variable "name" {
  description = "Prefix for resource names, e.g. travelbuddy-staging."
  type        = string
}

variable "create_github_oidc_provider" {
  description = "Create the account's GitHub OIDC provider. false when another environment in the same AWS account already made it."
  type        = bool
  default     = true
}

variable "github_repo" {
  description = "owner/repo allowed to deploy through GitHub Actions OIDC, e.g. GPREETHAMSAXON/TravelBuddy."
  type        = string
}

variable "acm_certificate_arn" {
  description = "ACM certificate (in ap-south-1) for the API hostname, e.g. api.staging.example.com."
  type        = string
}

variable "api_public_url" {
  description = "Public HTTPS URL of the API (the ACM certificate's hostname), e.g. https://api.staging.example.com. DigiLocker returns users here."
  type        = string
  validation {
    condition     = startswith(var.api_public_url, "https://")
    error_message = "api_public_url must start with https://."
  }
}

variable "vpc_cidr" {
  description = "A /16. Subnets are carved from it as /24s."
  type        = string
}

variable "single_nat_gateway" {
  description = "One NAT gateway for both AZs (cheaper) instead of one per AZ (survives an AZ outage)."
  type        = bool
  default     = true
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

variable "db_backup_retention_days" {
  description = "Automated backups and point-in-time recovery window (1-35 days)."
  type        = number
  default     = 7
}

variable "db_allocated_storage" {
  type    = number
  default = 20
}

variable "db_max_allocated_storage" {
  type    = number
  default = 100
}

variable "db_enhanced_monitoring" {
  description = "RDS Enhanced Monitoring (per-process OS metrics every 60 s)."
  type        = bool
  default     = false
}

variable "cache_node_type" {
  type    = string
  default = "cache.t4g.micro"
}

variable "cache_nodes" {
  description = "Valkey nodes. 2 or more turns on a replica in the other AZ with automatic failover."
  type        = number
  default     = 1
}

variable "api_desired_count" {
  description = "Tasks at launch, and the autoscaling minimum."
  type        = number
  default     = 2
}

variable "api_max_count" {
  description = "Autoscaling maximum."
  type        = number
  default     = 4
}

variable "log_retention_days" {
  type    = number
  default = 30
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
  description = "Razorpay key ID: rzp_test_... in staging, rzp_live_... in production. Its secret and the webhook secret live in the app secret."
  type        = string
  validation {
    condition     = startswith(var.razorpay_key_id, var.environment == "production" ? "rzp_live_" : "rzp_test_")
    error_message = "staging takes only Razorpay test keys (rzp_test_...), production only live keys (rzp_live_...)."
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

variable "sms_provider" {
  description = "Sign-in codes by SMS: \"log\" (staging) or \"msg91\" (needs MSG91_AUTH_KEY in the app secret and msg91_otp_template_id)."
  type        = string
  default     = "log"
  validation {
    condition     = contains(["log", "msg91"], var.sms_provider)
    error_message = "sms_provider must be log or msg91."
  }
}

variable "msg91_otp_template_id" {
  description = "DLT-registered MSG91 OTP template (variable otp)."
  type        = string
  default     = ""
}

variable "email_provider" {
  description = "Sign-in codes by email: \"log\" (staging) or \"smtp\" (Amazon SES; needs SMTP_PASSWORD in the app secret)."
  type        = string
  default     = "log"
  validation {
    condition     = contains(["log", "smtp"], var.email_provider)
    error_message = "email_provider must be log or smtp."
  }
}

variable "smtp_host" {
  type    = string
  default = "email-smtp.ap-south-1.amazonaws.com"
}

variable "smtp_username" {
  description = "SES SMTP user name (its password goes in the app secret as SMTP_PASSWORD)."
  type        = string
  default     = ""
}

variable "email_from" {
  type    = string
  default = "TravelBuddy <no-reply@travelbuddy.app>"
}

variable "kyc_provider" {
  description = "\"stub\" (staging; approves test documents) or \"manual\" (every case to the admin review queue). A vendor adapter can be added later."
  type        = string
  default     = "stub"
  validation {
    condition     = contains(["stub", "manual"], var.kyc_provider)
    error_message = "kyc_provider must be stub or manual."
  }
}

variable "admin_mfa_required" {
  description = "Admin routes need a second factor (TOTP). Production refuses false."
  type        = bool
  default     = true
}

variable "cors_allowed_origins" {
  description = "Browser origins allowed to call the API (the mobile app needs none)."
  type        = list(string)
  default     = []
}

variable "waf_enabled" {
  type    = bool
  default = false
}

variable "waf_count_only" {
  description = "Count matches instead of blocking (for a new environment's first week)."
  type        = bool
  default     = false
}

variable "waf_rate_limit_per_5m" {
  description = "Requests per client IP per 5 minutes before WAF blocks it."
  type        = number
  default     = 3000
}

variable "waf_rate_exempt_cidrs" {
  description = "Addresses exempt from the WAF rate rule, e.g. the load-test machine (x.x.x.x/32). Keep empty in production."
  type        = list(string)
  default     = []
}

variable "alarms_enabled" {
  description = "CloudWatch alarms (to alarm_emails) and alarm-driven deploy rollback."
  type        = bool
  default     = false
}

variable "alarm_emails" {
  description = "On-call addresses for alarms. Each must confirm the SNS subscription email."
  type        = list(string)
  default     = []
}

variable "admin_console_domain" {
  description = "Hostname for the admin console, e.g. admin.staging.example.com. Empty: use the CloudFront domain."
  type        = string
  default     = ""
}

variable "admin_console_certificate_arn" {
  description = "ACM certificate for admin_console_domain. CloudFront needs it in us-east-1."
  type        = string
  default     = ""
  validation {
    condition     = var.admin_console_certificate_arn == "" || can(regex("^arn:aws:acm:us-east-1:", var.admin_console_certificate_arn))
    error_message = "CloudFront certificates must be in us-east-1."
  }
}

variable "admin_console_web_acl_arn" {
  description = "Optional CloudFront (global) WAF web ACL for the console, e.g. one that allows only office IPs."
  type        = string
  default     = ""
}

variable "default_city" {
  description = "City slug used when a request names none. Must exist and be active."
  type        = string
  default     = "visakhapatnam"
}

variable "partner_hotel_providers" {
  description = "Hotel partner adapters. \"stub\" (sample offers) is refused in production; empty shows \"coming soon\"."
  type        = list(string)
  default     = []
}

variable "partner_rental_providers" {
  description = "Car rental partner adapters (as partner_hotel_providers)."
  type        = list(string)
  default     = []
}

variable "partner_transport_providers" {
  description = "Transport adapters. \"fares\" shows typical fares from our own rate table."
  type        = list(string)
  default     = ["fares"]
}
