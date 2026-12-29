variable "github_repo" {
  description = "owner/repo allowed to deploy (only its \"production\" GitHub environment), e.g. GPREETHAMSAXON/TravelBuddy."
  type        = string
}

variable "create_github_oidc_provider" {
  description = "false if staging shares this AWS account (it already made the provider). A separate production account is better."
  type        = bool
  default     = true
}

variable "acm_certificate_arn" {
  description = "ACM certificate (ap-south-1) for the production API hostname, e.g. api.travelbuddy.app."
  type        = string
}

variable "api_public_url" {
  description = "e.g. https://api.travelbuddy.app"
  type        = string
}

variable "razorpay_key_id" {
  description = "Live key ID (rzp_live_...). Its secret and the webhook secret go in the app secret."
  type        = string
}

variable "msg91_otp_template_id" {
  description = "DLT-registered MSG91 template for sign-in codes (variable otp)."
  type        = string
}

variable "msg91_sos_template_id" {
  description = "DLT-registered MSG91 template for the SOS alert (variables name, link)."
  type        = string
}

variable "msg91_sos_all_clear_template_id" {
  description = "DLT-registered MSG91 template for the all-clear (variable name)."
  type        = string
}

variable "smtp_username" {
  description = "Amazon SES SMTP user name (ap-south-1). The SMTP password goes in the app secret as SMTP_PASSWORD."
  type        = string
}

variable "email_from" {
  description = "From address on a domain verified in SES (DKIM on)."
  type        = string
  default     = "TravelBuddy <no-reply@travelbuddy.app>"
}

variable "google_client_ids" {
  type    = list(string)
  default = []
}

variable "terms_version" {
  type    = string
  default = "2026-12-01"
}

variable "privacy_version" {
  type    = string
  default = "2026-12-01"
}

variable "llm_provider" {
  type    = string
  default = "anthropic"
}

variable "llm_model" {
  type    = string
  default = "claude-haiku-5-5"
}

variable "embed_provider" {
  type    = string
  default = "voyage"
}

variable "alarm_emails" {
  description = "On-call addresses (see docs/runbooks/on-call.md). At least one."
  type        = list(string)
  validation {
    condition     = length(var.alarm_emails) > 0
    error_message = "production needs at least one alarm email."
  }
}

variable "waf_count_only" {
  description = "true for the first days after launch while you check WAF's sampled requests for false positives; then false."
  type        = bool
  default     = false
}

variable "api_image_tag" {
  type    = string
  default = "bootstrap"
}

variable "admin_console_domain" {
  description = "Admin console hostname, e.g. admin.prod.example.com. Empty: the CloudFront domain."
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

variable "partner_hotel_providers" {
  description = "Hotel partner adapters, once contracts are signed (never \"stub\")."
  type        = list(string)
  default     = []
}

variable "partner_rental_providers" {
  description = "Car rental partner adapters, once contracts are signed (never \"stub\")."
  type        = list(string)
  default     = []
}
