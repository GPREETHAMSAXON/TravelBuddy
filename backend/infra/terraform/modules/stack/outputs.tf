output "alb_dns_name" {
  description = "Point the API hostname (CNAME or alias) here."
  value       = aws_lb.api.dns_name
}

output "ecr_api_repository_url" {
  value = aws_ecr_repository.api.repository_url
}

output "ecr_ai_repository_url" {
  value = aws_ecr_repository.ai.repository_url
}

output "github_variables" {
  description = "Set these as GitHub repository variables (Settings > Secrets and variables > Actions > Variables)."
  value = {
    AWS_DEPLOY_ROLE_ARN = aws_iam_role.github_deploy.arn
    ECS_CLUSTER         = aws_ecs_cluster.main.name
    ECS_API_SERVICE     = aws_ecs_service.api.name
    ADMIN_BUCKET        = aws_s3_bucket.admin.bucket
    ADMIN_DISTRIBUTION  = aws_cloudfront_distribution.admin.id
  }
}

output "db_endpoint" {
  value = aws_db_instance.main.address
}

output "cache_endpoint" {
  value = aws_elasticache_replication_group.cache.primary_endpoint_address
}

output "media_cdn_domain" {
  description = "CloudFront domain serving processed avatars."
  value       = aws_cloudfront_distribution.media.domain_name
}

output "kyc_bucket" {
  description = "Private bucket for identity documents."
  value       = aws_s3_bucket.kyc.bucket
}

output "admin_task_family" {
  description = "Run operator commands with: aws ecs run-task --task-definition <this> --overrides (command: grant-admin you@example.com)."
  value       = aws_ecs_task_definition.admin.family
}

output "alarm_topic_arn" {
  description = "SNS topic that receives alarms (add more subscribers, e.g. a chat webhook, here)."
  value       = var.alarms_enabled ? aws_sns_topic.alarms[0].arn : null
}

output "dashboard_name" {
  value = aws_cloudwatch_dashboard.api.dashboard_name
}

output "admin_console_url" {
  description = "Where staff sign in to the admin console."
  value       = local.admin_origin
}
