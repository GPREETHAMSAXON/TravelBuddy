# Phase 9 moved everything into ../../modules/stack. These blocks move an
# already-applied staging state there without destroying anything; they can
# be deleted once every copy of the staging state has been applied once.

moved {
  from = module.vpc
  to   = module.stack.module.vpc
}

moved {
  from = aws_security_group.alb
  to   = module.stack.aws_security_group.alb
}

moved {
  from = aws_vpc_security_group_ingress_rule.alb_https
  to   = module.stack.aws_vpc_security_group_ingress_rule.alb_https
}

moved {
  from = aws_vpc_security_group_ingress_rule.alb_http
  to   = module.stack.aws_vpc_security_group_ingress_rule.alb_http
}

moved {
  from = aws_vpc_security_group_egress_rule.alb_to_api
  to   = module.stack.aws_vpc_security_group_egress_rule.alb_to_api
}

moved {
  from = aws_security_group.api
  to   = module.stack.aws_security_group.api
}

moved {
  from = aws_vpc_security_group_ingress_rule.api_from_alb
  to   = module.stack.aws_vpc_security_group_ingress_rule.api_from_alb
}

moved {
  from = aws_vpc_security_group_egress_rule.api_all
  to   = module.stack.aws_vpc_security_group_egress_rule.api_all
}

moved {
  from = aws_security_group.db
  to   = module.stack.aws_security_group.db
}

moved {
  from = aws_vpc_security_group_ingress_rule.db_from_api
  to   = module.stack.aws_vpc_security_group_ingress_rule.db_from_api
}

moved {
  from = aws_security_group.cache
  to   = module.stack.aws_security_group.cache
}

moved {
  from = aws_vpc_security_group_ingress_rule.cache_from_api
  to   = module.stack.aws_vpc_security_group_ingress_rule.cache_from_api
}

moved {
  from = aws_db_parameter_group.pg
  to   = module.stack.aws_db_parameter_group.pg
}

moved {
  from = aws_db_instance.main
  to   = module.stack.aws_db_instance.main
}

moved {
  from = aws_elasticache_subnet_group.cache
  to   = module.stack.aws_elasticache_subnet_group.cache
}

moved {
  from = aws_elasticache_replication_group.cache
  to   = module.stack.aws_elasticache_replication_group.cache
}

moved {
  from = aws_ecr_repository.api
  to   = module.stack.aws_ecr_repository.api
}

moved {
  from = aws_ecr_lifecycle_policy.api
  to   = module.stack.aws_ecr_lifecycle_policy.api
}

moved {
  from = aws_ecr_repository.ai
  to   = module.stack.aws_ecr_repository.ai
}

moved {
  from = aws_ecr_lifecycle_policy.ai
  to   = module.stack.aws_ecr_lifecycle_policy.ai
}

moved {
  from = aws_ecs_cluster.main
  to   = module.stack.aws_ecs_cluster.main
}

moved {
  from = aws_cloudwatch_log_group.api
  to   = module.stack.aws_cloudwatch_log_group.api
}

moved {
  from = aws_iam_role.execution
  to   = module.stack.aws_iam_role.execution
}

moved {
  from = aws_iam_role_policy_attachment.execution_managed
  to   = module.stack.aws_iam_role_policy_attachment.execution_managed
}

moved {
  from = aws_iam_role_policy.execution_secrets
  to   = module.stack.aws_iam_role_policy.execution_secrets
}

moved {
  from = aws_iam_role.task
  to   = module.stack.aws_iam_role.task
}

moved {
  from = aws_ecs_task_definition.api
  to   = module.stack.aws_ecs_task_definition.api
}

moved {
  from = aws_ecs_task_definition.migrate
  to   = module.stack.aws_ecs_task_definition.migrate
}

moved {
  from = aws_lb.api
  to   = module.stack.aws_lb.api
}

moved {
  from = aws_lb_target_group.api
  to   = module.stack.aws_lb_target_group.api
}

moved {
  from = aws_lb_listener.https
  to   = module.stack.aws_lb_listener.https
}

moved {
  from = aws_lb_listener.http_redirect
  to   = module.stack.aws_lb_listener.http_redirect
}

moved {
  from = aws_ecs_service.api
  to   = module.stack.aws_ecs_service.api
}

moved {
  from = aws_kms_key.kyc
  to   = module.stack.aws_kms_key.kyc
}

moved {
  from = aws_kms_alias.kyc
  to   = module.stack.aws_kms_alias.kyc
}

moved {
  from = aws_s3_bucket.kyc
  to   = module.stack.aws_s3_bucket.kyc
}

moved {
  from = aws_s3_bucket_ownership_controls.kyc
  to   = module.stack.aws_s3_bucket_ownership_controls.kyc
}

moved {
  from = aws_s3_bucket_public_access_block.kyc
  to   = module.stack.aws_s3_bucket_public_access_block.kyc
}

moved {
  from = aws_s3_bucket_server_side_encryption_configuration.kyc
  to   = module.stack.aws_s3_bucket_server_side_encryption_configuration.kyc
}

moved {
  from = aws_s3_bucket_lifecycle_configuration.kyc
  to   = module.stack.aws_s3_bucket_lifecycle_configuration.kyc
}

moved {
  from = aws_s3_bucket_policy.kyc
  to   = module.stack.aws_s3_bucket_policy.kyc
}

moved {
  from = aws_iam_role_policy.task_kyc
  to   = module.stack.aws_iam_role_policy.task_kyc
}

moved {
  from = aws_ecs_task_definition.admin
  to   = module.stack.aws_ecs_task_definition.admin
}

moved {
  from = aws_iam_role.scheduler
  to   = module.stack.aws_iam_role.scheduler
}

moved {
  from = aws_iam_role_policy.scheduler_run_admin
  to   = module.stack.aws_iam_role_policy.scheduler_run_admin
}

moved {
  from = aws_scheduler_schedule.purge_kyc
  to   = module.stack.aws_scheduler_schedule.purge_kyc
}

moved {
  from = aws_s3_bucket.media
  to   = module.stack.aws_s3_bucket.media
}

moved {
  from = aws_s3_bucket_ownership_controls.media
  to   = module.stack.aws_s3_bucket_ownership_controls.media
}

moved {
  from = aws_s3_bucket_public_access_block.media
  to   = module.stack.aws_s3_bucket_public_access_block.media
}

moved {
  from = aws_s3_bucket_server_side_encryption_configuration.media
  to   = module.stack.aws_s3_bucket_server_side_encryption_configuration.media
}

moved {
  from = aws_s3_bucket_lifecycle_configuration.media
  to   = module.stack.aws_s3_bucket_lifecycle_configuration.media
}

moved {
  from = aws_cloudfront_origin_access_control.media
  to   = module.stack.aws_cloudfront_origin_access_control.media
}

moved {
  from = aws_cloudfront_distribution.media
  to   = module.stack.aws_cloudfront_distribution.media
}

moved {
  from = aws_s3_bucket_policy.media
  to   = module.stack.aws_s3_bucket_policy.media
}

moved {
  from = aws_iam_role_policy.task_media
  to   = module.stack.aws_iam_role_policy.task_media
}

moved {
  from = aws_secretsmanager_secret.app
  to   = module.stack.aws_secretsmanager_secret.app
}

moved {
  from = aws_iam_openid_connect_provider.github
  to   = module.stack.aws_iam_openid_connect_provider.github[0]
}

moved {
  from = aws_iam_role.github_deploy
  to   = module.stack.aws_iam_role.github_deploy
}

moved {
  from = aws_iam_role_policy.github_deploy
  to   = module.stack.aws_iam_role_policy.github_deploy
}
