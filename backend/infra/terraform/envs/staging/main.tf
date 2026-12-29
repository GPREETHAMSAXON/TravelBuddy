# Staging: the shared stack (../../modules/stack) at staging size, with test
# providers (logged SMS and email, stub KYC, Razorpay test keys).

module "stack" {
  source = "../../modules/stack"

  environment                 = "staging"
  name                        = var.name
  create_github_oidc_provider = var.create_github_oidc_provider
  github_repo                 = var.github_repo
  acm_certificate_arn         = var.acm_certificate_arn
  api_public_url              = var.api_public_url

  vpc_cidr           = var.vpc_cidr
  single_nat_gateway = true

  db_instance_class        = var.db_instance_class
  db_multi_az              = var.db_multi_az
  db_backup_retention_days = 7
  cache_node_type          = var.cache_node_type
  cache_nodes              = 1

  api_desired_count = var.api_desired_count
  api_max_count     = max(var.api_desired_count, 4)
  api_cpu           = var.api_cpu
  api_memory        = var.api_memory
  api_image_tag     = var.api_image_tag

  google_client_ids  = var.google_client_ids
  terms_version      = var.terms_version
  privacy_version    = var.privacy_version
  push_provider      = var.push_provider
  razorpay_key_id    = var.razorpay_key_id
  commission_percent = var.commission_percent

  sms_provider                    = "log"
  email_provider                  = "log"
  kyc_provider                    = "stub"
  admin_mfa_required              = true
  sos_sms_provider                = var.sos_sms_provider
  msg91_sos_template_id           = var.msg91_sos_template_id
  msg91_sos_all_clear_template_id = var.msg91_sos_all_clear_template_id

  llm_provider   = var.llm_provider
  llm_model      = var.llm_model
  embed_provider = var.embed_provider

  waf_enabled           = var.waf_enabled
  waf_rate_exempt_cidrs = var.waf_rate_exempt_cidrs
  alarms_enabled        = length(var.alarm_emails) > 0
  alarm_emails          = var.alarm_emails

  admin_console_domain          = var.admin_console_domain
  admin_console_certificate_arn = var.admin_console_certificate_arn
  admin_console_web_acl_arn     = var.admin_console_web_acl_arn

  # Sample hotels and rental cars until partner contracts are signed.
  partner_hotel_providers  = ["stub"]
  partner_rental_providers = ["stub"]
}
