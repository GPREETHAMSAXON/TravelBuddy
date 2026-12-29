# Production: the same stack as staging (../../modules/stack), sized and
# configured for launch in Visakhapatnam.
#
# Sizing comes from the Phase 9 load test (docs/load-test.md): at 10x the
# launch forecast (200 requests/s) the API used ~0.45 vCPU and PostgreSQL
# ~0.4 vCPU. Two 1 vCPU tasks (one per AZ) leave 4x headroom; autoscaling
# adds up to 6. db.t4g.large leaves the database the same margin.

module "stack" {
  source = "../../modules/stack"

  environment                 = "production"
  name                        = "travelbuddy-production"
  create_github_oidc_provider = var.create_github_oidc_provider
  github_repo                 = var.github_repo
  acm_certificate_arn         = var.acm_certificate_arn
  api_public_url              = var.api_public_url

  vpc_cidr           = "10.30.0.0/16"
  single_nat_gateway = false # one NAT per AZ

  db_instance_class        = "db.t4g.large"
  db_multi_az              = true
  db_backup_retention_days = 35 # the longest RDS allows; PITR to any second in it
  db_allocated_storage     = 50
  db_max_allocated_storage = 500
  db_enhanced_monitoring   = true
  cache_node_type          = "cache.t4g.small"
  cache_nodes              = 2 # replica in the other AZ, automatic failover

  api_desired_count  = 2
  api_max_count      = 6
  api_cpu            = 1024
  api_memory         = 2048
  api_image_tag      = var.api_image_tag
  log_retention_days = 400 # DPDP Rules: logs of processing kept at least a year

  google_client_ids  = var.google_client_ids
  terms_version      = var.terms_version
  privacy_version    = var.privacy_version
  razorpay_key_id    = var.razorpay_key_id
  commission_percent = 15

  # Real delivery everywhere. Each needs its key in the app secret first
  # (see modules/stack/secrets.tf); the API refuses to start otherwise.
  push_provider                   = "fcm"
  sms_provider                    = "msg91"
  msg91_otp_template_id           = var.msg91_otp_template_id
  sos_sms_provider                = "msg91"
  msg91_sos_template_id           = var.msg91_sos_template_id
  msg91_sos_all_clear_template_id = var.msg91_sos_all_clear_template_id
  email_provider                  = "smtp"
  smtp_username                   = var.smtp_username
  email_from                      = var.email_from
  kyc_provider                    = "manual" # admins review every case until a KYC vendor is contracted
  admin_mfa_required              = true

  llm_provider   = var.llm_provider
  llm_model      = var.llm_model
  embed_provider = var.embed_provider

  waf_enabled    = true
  waf_count_only = var.waf_count_only
  alarms_enabled = true
  alarm_emails   = var.alarm_emails

  admin_console_domain          = var.admin_console_domain
  admin_console_certificate_arn = var.admin_console_certificate_arn
  admin_console_web_acl_arn     = var.admin_console_web_acl_arn

  # Empty until partner contracts are signed: the app shows "coming soon".
  partner_hotel_providers  = var.partner_hotel_providers
  partner_rental_providers = var.partner_rental_providers
}
