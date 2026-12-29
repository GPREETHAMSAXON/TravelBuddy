# Identity documents (Phase 3). A separate private bucket, encrypted with
# its own KMS key, never behind CloudFront:
#   uploads/    raw files the app PUTs; expired after 1 day if never used
#   documents/  files attached to a verification case; the API deletes them
#               30 days after the decision (admin purge-kyc, daily). The
#               lifecycle rule is a backstop in case the job stops running.
# Only the API task role can read or write, and only over TLS.

resource "aws_kms_key" "kyc" {
  description             = "${var.name} identity documents"
  enable_key_rotation     = true
  deletion_window_in_days = 30
}

resource "aws_kms_alias" "kyc" {
  name          = "alias/${var.name}-kyc"
  target_key_id = aws_kms_key.kyc.key_id
}

resource "aws_s3_bucket" "kyc" {
  bucket = "${var.name}-kyc-${data.aws_caller_identity.current.account_id}"
}

resource "aws_s3_bucket_ownership_controls" "kyc" {
  bucket = aws_s3_bucket.kyc.id
  rule { object_ownership = "BucketOwnerEnforced" }
}

resource "aws_s3_bucket_public_access_block" "kyc" {
  bucket                  = aws_s3_bucket.kyc.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "kyc" {
  bucket = aws_s3_bucket.kyc.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = aws_kms_key.kyc.arn
    }
    bucket_key_enabled = true
  }
}

# No versioning: a delete must really delete.
resource "aws_s3_bucket_lifecycle_configuration" "kyc" {
  bucket = aws_s3_bucket.kyc.id

  rule {
    id     = "expire-unused-uploads"
    status = "Enabled"
    filter { prefix = "uploads/" }
    expiration { days = 1 }
    abort_incomplete_multipart_upload { days_after_initiation = 1 }
  }

  rule {
    id     = "backstop-document-retention"
    status = "Enabled"
    filter { prefix = "documents/" }
    expiration { days = 90 }
  }
}

data "aws_iam_policy_document" "kyc_bucket" {
  statement {
    sid       = "DenyInsecureTransport"
    effect    = "Deny"
    actions   = ["s3:*"]
    resources = [aws_s3_bucket.kyc.arn, "${aws_s3_bucket.kyc.arn}/*"]
    principals {
      type        = "*"
      identifiers = ["*"]
    }
    condition {
      test     = "Bool"
      variable = "aws:SecureTransport"
      values   = ["false"]
    }
  }
}

resource "aws_s3_bucket_policy" "kyc" {
  bucket     = aws_s3_bucket.kyc.id
  policy     = data.aws_iam_policy_document.kyc_bucket.json
  depends_on = [aws_s3_bucket_public_access_block.kyc]
}

# The API signs upload links, reads and moves documents, and deletes them.
# Presigned links act with these permissions, including the KMS key.
resource "aws_iam_role_policy" "task_kyc" {
  name = "kyc-bucket"
  role = aws_iam_role.task.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource = ["${aws_s3_bucket.kyc.arn}/uploads/*", "${aws_s3_bucket.kyc.arn}/documents/*"]
      },
      {
        Effect   = "Allow"
        Action   = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource = [aws_kms_key.kyc.arn]
      },
    ]
  })
}

# --- Daily purge of old document images ---------------------------------------

resource "aws_ecs_task_definition" "admin" {
  family                   = "${var.name}-admin"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = aws_iam_role.execution.arn
  task_role_arn            = aws_iam_role.task.arn

  container_definitions = jsonencode([{
    name                   = "admin"
    image                  = local.api_image
    essential              = true
    readonlyRootFilesystem = true
    entryPoint             = ["/usr/local/bin/admin"]
    command                = ["purge-kyc"]
    environment            = local.app_environment
    secrets                = local.app_secrets
    logConfiguration       = merge(local.log_config, { options = merge(local.log_config.options, { awslogs-stream-prefix = "admin" }) })
  }])
}

data "aws_iam_policy_document" "scheduler_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["scheduler.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }
  }
}

resource "aws_iam_role" "scheduler" {
  name               = "${var.name}-scheduler"
  assume_role_policy = data.aws_iam_policy_document.scheduler_assume.json
}

resource "aws_iam_role_policy" "scheduler_run_admin" {
  name = "run-admin-task"
  role = aws_iam_role.scheduler.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        # Any revision: CI registers a new one with each release's image.
        Effect    = "Allow"
        Action    = ["ecs:RunTask"]
        Resource  = ["${trimsuffix(aws_ecs_task_definition.admin.arn, ":${aws_ecs_task_definition.admin.revision}")}:*"]
        Condition = { ArnEquals = { "ecs:cluster" = aws_ecs_cluster.main.arn } }
      },
      {
        Effect   = "Allow"
        Action   = ["iam:PassRole"]
        Resource = [aws_iam_role.execution.arn, aws_iam_role.task.arn]
      },
    ]
  })
}

resource "aws_scheduler_schedule" "purge_kyc" {
  name                         = "${var.name}-purge-kyc"
  schedule_expression          = "cron(30 21 * * ? *)" # 03:00 IST
  schedule_expression_timezone = "UTC"
  flexible_time_window { mode = "OFF" }

  target {
    arn      = aws_ecs_cluster.main.arn
    role_arn = aws_iam_role.scheduler.arn

    ecs_parameters {
      # Unqualified ARN: always the latest revision.
      task_definition_arn = trimsuffix(aws_ecs_task_definition.admin.arn, ":${aws_ecs_task_definition.admin.revision}")
      launch_type         = "FARGATE"
      network_configuration {
        subnets          = module.vpc.private_subnets
        security_groups  = [aws_security_group.api.id]
        assign_public_ip = false
      }
    }

    retry_policy {
      maximum_retry_attempts = 2
    }
  }
}
