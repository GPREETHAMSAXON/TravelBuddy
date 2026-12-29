output "alb_dns_name" {
  description = "Point the staging API hostname (CNAME or alias) here."
  value       = module.stack.alb_dns_name
}

output "ecr_api_repository_url" {
  value = module.stack.ecr_api_repository_url
}

output "ecr_ai_repository_url" {
  value = module.stack.ecr_ai_repository_url
}

output "github_variables" {
  description = "Set these as GitHub repository variables (Settings > Secrets and variables > Actions > Variables)."
  value       = module.stack.github_variables
}

output "db_endpoint" {
  value = module.stack.db_endpoint
}

output "cache_endpoint" {
  value = module.stack.cache_endpoint
}

output "media_cdn_domain" {
  value = module.stack.media_cdn_domain
}

output "kyc_bucket" {
  value = module.stack.kyc_bucket
}

output "admin_task_family" {
  value = module.stack.admin_task_family
}

output "dashboard_name" {
  value = module.stack.dashboard_name
}

output "admin_console_url" {
  description = "Where staff sign in to the admin console."
  value       = module.stack.admin_console_url
}
