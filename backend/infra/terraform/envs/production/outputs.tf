output "alb_dns_name" {
  description = "Point the production API hostname (api.<domain>) (CNAME or alias) here."
  value       = module.stack.alb_dns_name
}

output "ecr_api_repository_url" {
  value = module.stack.ecr_api_repository_url
}

output "ecr_ai_repository_url" {
  value = module.stack.ecr_ai_repository_url
}

output "github_variables" {
  description = "Set these as variables of the GitHub \"production\" environment (Settings > Environments > production)."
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

output "alarm_topic_arn" {
  value = module.stack.alarm_topic_arn
}

output "admin_console_url" {
  description = "Where staff sign in to the admin console."
  value       = module.stack.admin_console_url
}
