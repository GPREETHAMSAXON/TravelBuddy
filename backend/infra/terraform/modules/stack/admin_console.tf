# Admin console (Phase 10): the static React app in backend/admin, served
# from a private bucket through CloudFront. CI uploads the build; Terraform
# owns config.json, so each environment points at its own API.
#
# Security headers are set at the edge. The Content-Security-Policy allows
# scripts and styles from the console itself only, API calls to this
# environment's API, and images from the console, the avatar CDN and the
# KYC bucket (staff see identity photos through short-lived presigned URLs).

locals {
  admin_domain = var.admin_console_domain != "" ? var.admin_console_domain : aws_cloudfront_distribution.admin.domain_name
  admin_origin = "https://${local.admin_domain}"
  admin_csp = join("; ", [
    "default-src 'self'",
    "script-src 'self'",
    "style-src 'self'",
    "img-src 'self' data: https://${aws_cloudfront_distribution.media.domain_name} https://${aws_s3_bucket.kyc.bucket_regional_domain_name}",
    "connect-src 'self' ${trimsuffix(var.api_public_url, "/")}",
    "font-src 'self'",
    "object-src 'none'",
    "base-uri 'none'",
    "form-action 'self'",
    "frame-ancestors 'none'",
  ])
}

resource "aws_s3_bucket" "admin" {
  bucket = "${var.name}-admin-${data.aws_caller_identity.current.account_id}"
}

resource "aws_s3_bucket_ownership_controls" "admin" {
  bucket = aws_s3_bucket.admin.id
  rule { object_ownership = "BucketOwnerEnforced" }
}

resource "aws_s3_bucket_public_access_block" "admin" {
  bucket                  = aws_s3_bucket.admin.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_server_side_encryption_configuration" "admin" {
  bucket = aws_s3_bucket.admin.id
  rule {
    apply_server_side_encryption_by_default { sse_algorithm = "AES256" }
  }
}

resource "aws_s3_bucket_versioning" "admin" {
  bucket = aws_s3_bucket.admin.id
  versioning_configuration { status = "Enabled" } # roll back a bad deploy
}

resource "aws_s3_bucket_lifecycle_configuration" "admin" {
  bucket = aws_s3_bucket.admin.id
  rule {
    id     = "expire-old-builds"
    status = "Enabled"
    filter {}
    noncurrent_version_expiration { noncurrent_days = 30 }
  }
}

resource "aws_s3_object" "admin_config" {
  bucket        = aws_s3_bucket.admin.id
  key           = "config.json"
  content       = jsonencode({ apiBaseUrl = trimsuffix(var.api_public_url, "/") })
  content_type  = "application/json"
  cache_control = "no-store"
}

resource "aws_cloudfront_origin_access_control" "admin" {
  name                              = "${var.name}-admin"
  origin_access_control_origin_type = "s3"
  signing_behavior                  = "always"
  signing_protocol                  = "sigv4"
}

resource "aws_cloudfront_response_headers_policy" "admin" {
  name = "${var.name}-admin-security"

  security_headers_config {
    content_security_policy {
      content_security_policy = local.admin_csp
      override                = true
    }
    strict_transport_security {
      access_control_max_age_sec = 31536000
      include_subdomains         = true
      override                   = true
    }
    content_type_options { override = true }
    frame_options {
      frame_option = "DENY"
      override     = true
    }
    referrer_policy {
      referrer_policy = "no-referrer"
      override        = true
    }
  }

  custom_headers_config {
    items {
      header   = "Permissions-Policy"
      value    = "camera=(), microphone=(), geolocation=(), payment=()"
      override = true
    }
    items {
      header   = "X-Robots-Tag"
      value    = "noindex, nofollow"
      override = true
    }
  }
}

resource "aws_cloudfront_distribution" "admin" {
  enabled             = true
  comment             = "TravelBuddy ${var.environment} admin console"
  price_class         = "PriceClass_200"
  is_ipv6_enabled     = true
  default_root_object = "index.html"
  aliases             = var.admin_console_domain != "" ? [var.admin_console_domain] : []
  web_acl_id          = var.admin_console_web_acl_arn != "" ? var.admin_console_web_acl_arn : null

  origin {
    domain_name              = aws_s3_bucket.admin.bucket_regional_domain_name
    origin_id                = "admin-s3"
    origin_access_control_id = aws_cloudfront_origin_access_control.admin.id
  }

  # Hashed assets: cache for a long time (AWS managed "CachingOptimized").
  default_cache_behavior {
    target_origin_id           = "admin-s3"
    viewer_protocol_policy     = "redirect-to-https"
    allowed_methods            = ["GET", "HEAD"]
    cached_methods             = ["GET", "HEAD"]
    compress                   = true
    cache_policy_id            = "658327ea-f89d-4fab-a63d-7e88639e58f6"
    response_headers_policy_id = aws_cloudfront_response_headers_policy.admin.id
  }

  # index.html and config.json change on every deploy: never cache them
  # (AWS managed "CachingDisabled").
  dynamic "ordered_cache_behavior" {
    for_each = ["/index.html", "/config.json"]
    content {
      path_pattern               = ordered_cache_behavior.value
      target_origin_id           = "admin-s3"
      viewer_protocol_policy     = "redirect-to-https"
      allowed_methods            = ["GET", "HEAD"]
      cached_methods             = ["GET", "HEAD"]
      compress                   = true
      cache_policy_id            = "4135ea2d-6df8-44a3-9df3-4b5a84be39ad"
      response_headers_policy_id = aws_cloudfront_response_headers_policy.admin.id
    }
  }

  restrictions {
    geo_restriction { restriction_type = "none" }
  }

  viewer_certificate {
    cloudfront_default_certificate = var.admin_console_domain == ""
    acm_certificate_arn            = var.admin_console_domain != "" ? var.admin_console_certificate_arn : null
    ssl_support_method             = var.admin_console_domain != "" ? "sni-only" : null
    minimum_protocol_version       = var.admin_console_domain != "" ? "TLSv1.2_2021" : null
  }
}

data "aws_iam_policy_document" "admin_bucket" {
  statement {
    sid       = "CloudFrontReadsConsole"
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.admin.arn}/*"]
    principals {
      type        = "Service"
      identifiers = ["cloudfront.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "AWS:SourceArn"
      values   = [aws_cloudfront_distribution.admin.arn]
    }
  }
}

resource "aws_s3_bucket_policy" "admin" {
  bucket     = aws_s3_bucket.admin.id
  policy     = data.aws_iam_policy_document.admin_bucket.json
  depends_on = [aws_s3_bucket_public_access_block.admin]
}

# CI uploads builds and clears the CDN cache. It may not touch config.json.
data "aws_iam_policy_document" "github_admin_deploy" {
  statement {
    sid       = "ListConsoleBucket"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.admin.arn]
  }
  statement {
    sid       = "WriteConsoleBuild"
    actions   = ["s3:PutObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.admin.arn}/index.html", "${aws_s3_bucket.admin.arn}/assets/*", "${aws_s3_bucket.admin.arn}/favicon.svg"]
  }
  statement {
    sid       = "InvalidateConsole"
    actions   = ["cloudfront:CreateInvalidation", "cloudfront:GetInvalidation"]
    resources = [aws_cloudfront_distribution.admin.arn]
  }
}

resource "aws_iam_role_policy" "github_admin_deploy" {
  name   = "deploy-admin-console"
  role   = aws_iam_role.github_deploy.id
  policy = data.aws_iam_policy_document.github_admin_deploy.json
}
