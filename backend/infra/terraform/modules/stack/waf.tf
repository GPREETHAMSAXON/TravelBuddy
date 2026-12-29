# AWS WAF in front of the load balancer: AWS managed rule groups plus a
# per-IP rate rule. The API has its own finer limits (per user, per phone);
# this layer stops floods before they reach a task.
#
# Rules start in COUNT mode only if waf_count_only = true (use that for the
# first week of a new environment, read the sampled requests, then switch).

resource "aws_wafv2_web_acl" "api" {
  count = var.waf_enabled ? 1 : 0
  name  = "${var.name}-api"
  scope = "REGIONAL"

  default_action {
    allow {}
  }

  dynamic "rule" {
    for_each = {
      AWSManagedRulesAmazonIpReputationList = 10
      AWSManagedRulesCommonRuleSet          = 20
      AWSManagedRulesKnownBadInputsRuleSet  = 30
      AWSManagedRulesSQLiRuleSet            = 40
    }
    content {
      name     = rule.key
      priority = rule.value
      override_action {
        dynamic "none" {
          for_each = var.waf_count_only ? [] : [1]
          content {}
        }
        dynamic "count" {
          for_each = var.waf_count_only ? [1] : []
          content {}
        }
      }
      statement {
        managed_rule_group_statement {
          vendor_name = "AWS"
          name        = rule.key

          # Photo and KYC uploads go straight to S3 with presigned URLs, but
          # assistant chats and long messages can exceed the 8 KB body check.
          dynamic "rule_action_override" {
            for_each = rule.key == "AWSManagedRulesCommonRuleSet" ? ["SizeRestrictions_BODY"] : []
            content {
              name = rule_action_override.value
              action_to_use {
                count {}
              }
            }
          }
        }
      }
      visibility_config {
        cloudwatch_metrics_enabled = true
        metric_name                = "${var.name}-${rule.key}"
        sampled_requests_enabled   = true
      }
    }
  }

  # Per client IP over a rolling 5 minutes. Mobile carriers put many users
  # behind one IP (CGNAT), so this is deliberately generous.
  rule {
    name     = "rate-per-ip"
    priority = 100
    action {
      dynamic "block" {
        for_each = var.waf_count_only ? [] : [1]
        content {}
      }
      dynamic "count" {
        for_each = var.waf_count_only ? [1] : []
        content {}
      }
    }
    statement {
      rate_based_statement {
        limit              = var.waf_rate_limit_per_5m
        aggregate_key_type = "IP"
        # Load tests run from these addresses (staging only).
        dynamic "scope_down_statement" {
          for_each = length(var.waf_rate_exempt_cidrs) > 0 ? [1] : []
          content {
            not_statement {
              statement {
                ip_set_reference_statement {
                  arn = aws_wafv2_ip_set.exempt[0].arn
                }
              }
            }
          }
        }
      }
    }
    visibility_config {
      cloudwatch_metrics_enabled = true
      metric_name                = "${var.name}-rate-per-ip"
      sampled_requests_enabled   = true
    }
  }

  visibility_config {
    cloudwatch_metrics_enabled = true
    metric_name                = "${var.name}-api"
    sampled_requests_enabled   = true
  }
}

resource "aws_wafv2_ip_set" "exempt" {
  count              = var.waf_enabled && length(var.waf_rate_exempt_cidrs) > 0 ? 1 : 0
  name               = "${var.name}-rate-exempt"
  scope              = "REGIONAL"
  ip_address_version = "IPV4"
  addresses          = var.waf_rate_exempt_cidrs
}

resource "aws_wafv2_web_acl_association" "api" {
  count        = var.waf_enabled ? 1 : 0
  resource_arn = aws_lb.api.arn
  web_acl_arn  = aws_wafv2_web_acl.api[0].arn
}
