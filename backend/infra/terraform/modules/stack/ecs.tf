# Container registry, ECS cluster, load balancer, API service and the
# one-off migration task.

resource "aws_ecr_repository" "api" {
  name                 = "${var.name}-api"
  image_tag_mutability = "IMMUTABLE"
  image_scanning_configuration { scan_on_push = true }
  encryption_configuration { encryption_type = "KMS" }
}

resource "aws_ecr_lifecycle_policy" "api" {
  repository = aws_ecr_repository.api.name
  policy = jsonencode({
    rules = [{
      rulePriority = 1
      description  = "Keep the 30 most recent images"
      selection    = { tagStatus = "any", countType = "imageCountMoreThan", countNumber = 30 }
      action       = { type = "expire" }
    }]
  })
}

# The AI assistant service runs as a sidecar in the API task (Phase 8).
resource "aws_ecr_repository" "ai" {
  name                 = "${var.name}-ai"
  image_tag_mutability = "IMMUTABLE"
  image_scanning_configuration { scan_on_push = true }
  encryption_configuration { encryption_type = "KMS" }
}

resource "aws_ecr_lifecycle_policy" "ai" {
  repository = aws_ecr_repository.ai.name
  policy = jsonencode({
    rules = [{
      rulePriority = 1
      description  = "Keep the 30 most recent images"
      selection    = { tagStatus = "any", countType = "imageCountMoreThan", countNumber = 30 }
      action       = { type = "expire" }
    }]
  })
}

resource "aws_ecs_cluster" "main" {
  name = var.name
  setting {
    name  = "containerInsights"
    value = "enabled"
  }
}

resource "aws_cloudwatch_log_group" "api" {
  name              = "/ecs/${var.name}/api"
  retention_in_days = var.log_retention_days
}

# --- IAM -------------------------------------------------------------------

data "aws_iam_policy_document" "ecs_tasks_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ecs-tasks.amazonaws.com"]
    }
  }
}

# Used by ECS itself: pull images, write logs, read the DB secret.
resource "aws_iam_role" "execution" {
  name               = "${var.name}-ecs-execution"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

resource "aws_iam_role_policy_attachment" "execution_managed" {
  role       = aws_iam_role.execution.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonECSTaskExecutionRolePolicy"
}

resource "aws_iam_role_policy" "execution_secrets" {
  name = "read-app-secrets"
  role = aws_iam_role.execution.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = ["secretsmanager:GetSecretValue"]
      Resource = [aws_db_instance.main.master_user_secret[0].secret_arn, aws_secretsmanager_secret.app.arn]
    }]
  })
}

# Used by the application code. Permissions are attached per feature
# (media.tf for photos).
resource "aws_iam_role" "task" {
  name               = "${var.name}-api-task"
  assume_role_policy = data.aws_iam_policy_document.ecs_tasks_assume.json
}

# --- Task definitions ------------------------------------------------------

locals {
  # SMS and email codes are logged, not delivered, unless real providers are
  # chosen (MSG91 with DLT templates; Amazon SES over SMTP). Production
  # refuses "log" for both, and the stub KYC provider.
  api_image = "${aws_ecr_repository.api.repository_url}:${var.api_image_tag}"
  ai_image  = "${aws_ecr_repository.ai.repository_url}:${var.api_image_tag}"

  app_environment = [
    { name = "APP_ENV", value = var.environment },
    { name = "LOG_FORMAT", value = "json" },
    { name = "LOG_LEVEL", value = "info" },
    { name = "TRUST_PROXY", value = "true" },
    { name = "DB_HOST", value = aws_db_instance.main.address },
    { name = "DB_PORT", value = tostring(aws_db_instance.main.port) },
    { name = "DB_NAME", value = aws_db_instance.main.db_name },
    { name = "DB_USER", value = aws_db_instance.main.username },
    { name = "DB_SSLMODE", value = "require" },
    { name = "JWT_KEY_ID", value = "k1" },
    { name = "GOOGLE_CLIENT_IDS", value = join(",", var.google_client_ids) },
    { name = "SMS_PROVIDER", value = var.sms_provider },
    { name = "MSG91_OTP_TEMPLATE_ID", value = var.msg91_otp_template_id },
    { name = "EMAIL_PROVIDER", value = var.email_provider },
    { name = "SMTP_HOST", value = var.smtp_host },
    { name = "SMTP_PORT", value = "587" },
    { name = "SMTP_USERNAME", value = var.smtp_username },
    { name = "EMAIL_FROM", value = var.email_from },
    { name = "ADMIN_MFA_REQUIRED", value = tostring(var.admin_mfa_required) },
    { name = "CORS_ALLOWED_ORIGINS", value = join(",", distinct(concat([local.admin_origin], var.cors_allowed_origins))) },
    { name = "TERMS_VERSION", value = var.terms_version },
    { name = "PRIVACY_VERSION", value = var.privacy_version },
    { name = "S3_BUCKET", value = aws_s3_bucket.media.bucket },
    { name = "S3_REGION", value = "ap-south-1" },
    { name = "MEDIA_PUBLIC_BASE_URL", value = "https://${aws_cloudfront_distribution.media.domain_name}" },
    { name = "KYC_S3_BUCKET", value = aws_s3_bucket.kyc.bucket },
    { name = "KYC_PROVIDER", value = var.kyc_provider },
    { name = "API_PUBLIC_URL", value = var.api_public_url },
    # Live updates across tasks; ElastiCache has in-transit TLS, hence rediss.
    { name = "VALKEY_URL", value = "rediss://${aws_elasticache_replication_group.cache.primary_endpoint_address}:6379" },
    { name = "PUSH_PROVIDER", value = var.push_provider },
    { name = "PAYMENTS_ENABLED", value = "true" },
    { name = "PAYMENT_PROVIDER", value = "razorpay" },
    { name = "RAZORPAY_KEY_ID", value = var.razorpay_key_id },
    { name = "COMMISSION_PERCENT", value = tostring(var.commission_percent) },
    { name = "SOS_SMS_PROVIDER", value = var.sos_sms_provider },
    { name = "MSG91_SOS_TEMPLATE_ID", value = var.msg91_sos_template_id },
    { name = "MSG91_SOS_ALL_CLEAR_TEMPLATE_ID", value = var.msg91_sos_all_clear_template_id },
    # The assistant: the AI sidecar on localhost, and the tools it calls back
    # into, served only on localhost (never through the load balancer).
    { name = "AI_SERVICE_URL", value = "http://127.0.0.1:8090" },
    { name = "INTERNAL_HTTP_ADDR", value = "127.0.0.1:8081" },
    # Phase 10: the default city, and partner adapters per vertical.
    { name = "DEFAULT_CITY", value = var.default_city },
    { name = "PARTNER_HOTEL_PROVIDERS", value = join(",", var.partner_hotel_providers) },
    { name = "PARTNER_RENTAL_PROVIDERS", value = join(",", var.partner_rental_providers) },
    { name = "PARTNER_TRANSPORT_PROVIDERS", value = join(",", var.partner_transport_providers) },
  ]

  ai_environment = [
    { name = "APP_ENV", value = var.environment },
    { name = "LOG_LEVEL", value = "info" },
    { name = "CORE_API_URL", value = "http://127.0.0.1:8081" },
    { name = "LLM_PROVIDER", value = var.llm_provider },
    { name = "LLM_MODEL", value = var.llm_model },
    { name = "EMBED_PROVIDER", value = var.embed_provider },
  ]

  # INTERNAL_TOKEN is the same secret as the API's AI_INTERNAL_TOKEN. Model
  # keys are read only for the providers chosen: add them to the app secret
  # first (see secrets.tf).
  ai_secrets = concat(
    [{ name = "INTERNAL_TOKEN", valueFrom = "${aws_secretsmanager_secret.app.arn}:AI_INTERNAL_TOKEN::" }],
    [for s in [{ name = "ANTHROPIC_API_KEY", valueFrom = "${aws_secretsmanager_secret.app.arn}:ANTHROPIC_API_KEY::" }] : s if var.llm_provider == "anthropic"],
    [for s in [{ name = "OPENAI_API_KEY", valueFrom = "${aws_secretsmanager_secret.app.arn}:OPENAI_API_KEY::" }] : s if var.llm_provider == "openai" || var.embed_provider == "openai"],
    [for s in [{ name = "VOYAGE_API_KEY", valueFrom = "${aws_secretsmanager_secret.app.arn}:VOYAGE_API_KEY::" }] : s if var.embed_provider == "voyage"],
  )

  # FCM_CREDENTIALS_JSON is read only once push_provider is "fcm", and
  # MSG91_AUTH_KEY only once sos_sms_provider is "msg91": add each key to
  # the app secret first (see secrets.tf), or tasks will not start.
  fcm_secrets = [for s in [
    { name = "FCM_CREDENTIALS_JSON", valueFrom = "${aws_secretsmanager_secret.app.arn}:FCM_CREDENTIALS_JSON::" },
  ] : s if var.push_provider == "fcm"]

  # One MSG91 key serves both sign-in codes and SOS alerts.
  sms_secrets = [for s in [
    { name = "MSG91_AUTH_KEY", valueFrom = "${aws_secretsmanager_secret.app.arn}:MSG91_AUTH_KEY::" },
  ] : s if var.sos_sms_provider == "msg91" || var.sms_provider == "msg91"]

  # SES SMTP credentials (IAM user's SMTP password), only with email_provider = "smtp".
  email_secrets = [for s in [
    { name = "SMTP_PASSWORD", valueFrom = "${aws_secretsmanager_secret.app.arn}:SMTP_PASSWORD::" },
  ] : s if var.email_provider == "smtp"]

  app_secrets = concat(local.base_secrets, local.fcm_secrets, local.sms_secrets, local.email_secrets)

  base_secrets = [
    { name = "DB_PASSWORD", valueFrom = "${aws_db_instance.main.master_user_secret[0].secret_arn}:password::" },
    { name = "JWT_SIGNING_KEY", valueFrom = "${aws_secretsmanager_secret.app.arn}:JWT_SIGNING_KEY::" },
    { name = "OTP_SECRET", valueFrom = "${aws_secretsmanager_secret.app.arn}:OTP_SECRET::" },
    { name = "KYC_ID_HASH_SECRET", valueFrom = "${aws_secretsmanager_secret.app.arn}:KYC_ID_HASH_SECRET::" },
    { name = "RAZORPAY_KEY_SECRET", valueFrom = "${aws_secretsmanager_secret.app.arn}:RAZORPAY_KEY_SECRET::" },
    { name = "RAZORPAY_WEBHOOK_SECRET", valueFrom = "${aws_secretsmanager_secret.app.arn}:RAZORPAY_WEBHOOK_SECRET::" },
    { name = "AI_INTERNAL_TOKEN", valueFrom = "${aws_secretsmanager_secret.app.arn}:AI_INTERNAL_TOKEN::" },
    { name = "PARTNER_LINK_SECRET", valueFrom = "${aws_secretsmanager_secret.app.arn}:PARTNER_LINK_SECRET::" },
  ]

  log_config = {
    logDriver = "awslogs"
    options = {
      awslogs-group         = aws_cloudwatch_log_group.api.name
      awslogs-region        = "ap-south-1"
      awslogs-stream-prefix = "api"
    }
  }
}

resource "aws_ecs_task_definition" "api" {
  family                   = "${var.name}-api"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = var.api_cpu
  memory                   = var.api_memory
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn
  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "X86_64"
  }

  container_definitions = jsonencode([{
    name                   = "api"
    image                  = local.api_image
    essential              = true
    readonlyRootFilesystem = true
    portMappings           = [{ containerPort = 8080, protocol = "tcp" }]
    environment            = concat(local.app_environment, [{ name = "HTTP_ADDR", value = ":8080" }])
    secrets                = local.app_secrets
    logConfiguration       = local.log_config
    healthCheck = {
      command     = ["/usr/local/bin/api", "-healthcheck"]
      interval    = 15
      timeout     = 5
      retries     = 3
      startPeriod = 20
    }
    }, {
    # Not essential: if the assistant is down, the rest of the API carries on.
    name                   = "ai"
    image                  = local.ai_image
    essential              = false
    readonlyRootFilesystem = true
    environment            = local.ai_environment
    secrets                = local.ai_secrets
    logConfiguration       = merge(local.log_config, { options = merge(local.log_config.options, { awslogs-stream-prefix = "ai" }) })
    healthCheck = {
      command     = ["CMD", "python", "-c", "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8090/health', timeout=3).status == 200 else 1)"]
      interval    = 15
      timeout     = 5
      retries     = 3
      startPeriod = 20
    }
  }])
}

resource "aws_ecs_task_definition" "migrate" {
  family                   = "${var.name}-migrate"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  container_definitions = jsonencode([{
    name                   = "migrate"
    image                  = local.api_image
    essential              = true
    readonlyRootFilesystem = true
    entryPoint             = ["/usr/local/bin/migrate"]
    command                = ["up"]
    environment            = local.app_environment
    secrets                = local.app_secrets
    logConfiguration       = merge(local.log_config, { options = merge(local.log_config.options, { awslogs-stream-prefix = "migrate" }) })
  }])
}

# --- Load balancer -----------------------------------------------------------

resource "aws_lb" "api" {
  name                       = var.name
  load_balancer_type         = "application"
  subnets                    = module.vpc.public_subnets
  security_groups            = [aws_security_group.alb.id]
  drop_invalid_header_fields = true
  idle_timeout               = 120 # WebSockets (Phase 5) need longer than the 60 s default
}

resource "aws_lb_target_group" "api" {
  name                 = "${var.name}-api"
  port                 = 8080
  protocol             = "HTTP"
  target_type          = "ip"
  vpc_id               = module.vpc.vpc_id
  deregistration_delay = 30

  health_check {
    path                = "/v1/ready"
    matcher             = "200"
    interval            = 15
    healthy_threshold   = 2
    unhealthy_threshold = 3
  }
}

resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.api.arn
  port              = 443
  protocol          = "HTTPS"
  ssl_policy        = "ELBSecurityPolicy-TLS13-1-2-2021-06"
  certificate_arn   = var.acm_certificate_arn

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.api.arn
  }
}

resource "aws_lb_listener" "http_redirect" {
  load_balancer_arn = aws_lb.api.arn
  port              = 80
  protocol          = "HTTP"

  default_action {
    type = "redirect"
    redirect {
      port        = "443"
      protocol    = "HTTPS"
      status_code = "HTTP_301"
    }
  }
}

# --- Service -----------------------------------------------------------------

resource "aws_ecs_service" "api" {
  name                              = "api"
  cluster                           = aws_ecs_cluster.main.id
  task_definition                   = aws_ecs_task_definition.api.arn
  desired_count                     = var.api_desired_count
  launch_type                       = "FARGATE"
  health_check_grace_period_seconds = 30

  network_configuration {
    subnets          = module.vpc.private_subnets
    security_groups  = [aws_security_group.api.id]
    assign_public_ip = false
  }

  load_balancer {
    target_group_arn = aws_lb_target_group.api.arn
    container_name   = "api"
    container_port   = 8080
  }

  # Rolling deploys that never drop below full capacity: new tasks start and
  # pass health checks before old ones stop. A deploy rolls back by itself if
  # tasks fail to become healthy (circuit breaker) or, in production, if the
  # 5xx or latency alarms fire during the deploy.
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200

  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  dynamic "alarms" {
    for_each = var.alarms_enabled ? [1] : []
    content {
      alarm_names = [aws_cloudwatch_metric_alarm.alb_5xx[0].alarm_name, aws_cloudwatch_metric_alarm.api_latency[0].alarm_name]
      enable      = true
      rollback    = true
    }
  }

  # CI registers new task definition revisions on every deploy; autoscaling
  # owns the task count.
  lifecycle {
    ignore_changes = [task_definition, desired_count]
  }

  depends_on = [aws_lb_listener.https]
}

# --- Autoscaling ---------------------------------------------------------------

resource "aws_appautoscaling_target" "api" {
  service_namespace  = "ecs"
  resource_id        = "service/${aws_ecs_cluster.main.name}/${aws_ecs_service.api.name}"
  scalable_dimension = "ecs:service:DesiredCount"
  min_capacity       = var.api_desired_count
  max_capacity       = var.api_max_count
}

# Keep average CPU near 55%: the load test measured ~2 ms of API CPU per
# request, so one 1 vCPU task carries roughly 250 requests/s before queueing.
resource "aws_appautoscaling_policy" "api_cpu" {
  name               = "${var.name}-api-cpu"
  service_namespace  = aws_appautoscaling_target.api.service_namespace
  resource_id        = aws_appautoscaling_target.api.resource_id
  scalable_dimension = aws_appautoscaling_target.api.scalable_dimension
  policy_type        = "TargetTrackingScaling"

  target_tracking_scaling_policy_configuration {
    target_value       = 55
    scale_in_cooldown  = 300
    scale_out_cooldown = 60
    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
  }
}
