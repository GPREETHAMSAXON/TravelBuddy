# CloudWatch alarms for the launch targets, sent to an SNS topic (email to
# the on-call address). The API writes its own metrics to the log as
# CloudWatch Embedded Metric Format: namespace "TravelBuddy", dimensions
# Service=api and Environment=<env> (plus one of Module, Channel, Status,
# Table on the detailed series).
#
# Targets (master plan): 99.9% availability, p95 < 300 ms for reads,
# SOS alerts delivered within 10 s, ledger reconciles to the paisa.

locals {
  app_dims      = { Service = "api", Environment = var.environment }
  alarm_actions = var.alarms_enabled ? [aws_sns_topic.alarms[0].arn] : []
}

resource "aws_sns_topic" "alarms" {
  count = var.alarms_enabled ? 1 : 0
  name  = "${var.name}-alarms"
}

# Each address gets a confirmation email; alarms reach it only after the
# link in that email is clicked.
resource "aws_sns_topic_subscription" "alarm_email" {
  for_each  = var.alarms_enabled ? toset(var.alarm_emails) : toset([])
  topic_arn = aws_sns_topic.alarms[0].arn
  protocol  = "email"
  endpoint  = each.value
}

# More than 1% of requests answered 5xx over 5 minutes (and at least 10 of
# them, so a quiet night with two errors doesn't page anyone).
resource "aws_cloudwatch_metric_alarm" "alb_5xx" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-5xx-rate"
  alarm_description   = "Over 1% of API requests failed with 5xx. Runbook: docs/runbooks/incident-response.md"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = 1
  threshold           = 1
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions

  metric_query {
    id          = "rate"
    expression  = "IF(errors >= 10, 100 * errors / MAX([requests, 1]), 0)"
    label       = "5xx %"
    return_data = true
  }
  metric_query {
    id = "errors"
    metric {
      namespace   = "AWS/ApplicationELB"
      metric_name = "HTTPCode_Target_5XX_Count"
      dimensions  = { LoadBalancer = aws_lb.api.arn_suffix }
      period      = 300
      stat        = "Sum"
    }
  }
  metric_query {
    id = "requests"
    metric {
      namespace   = "AWS/ApplicationELB"
      metric_name = "RequestCount"
      dimensions  = { LoadBalancer = aws_lb.api.arn_suffix }
      period      = 300
      stat        = "Sum"
    }
  }
}

# p95 target response time above 300 ms for 10 minutes running.
resource "aws_cloudwatch_metric_alarm" "api_latency" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-p95-latency"
  alarm_description   = "API p95 latency over 300 ms for 10 minutes. Runbook: docs/runbooks/incident-response.md"
  namespace           = "AWS/ApplicationELB"
  metric_name         = "TargetResponseTime"
  dimensions          = { LoadBalancer = aws_lb.api.arn_suffix }
  extended_statistic  = "p95"
  period              = 300
  evaluation_periods  = 2
  threshold           = 0.3
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

resource "aws_cloudwatch_metric_alarm" "unhealthy_hosts" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-unhealthy-tasks"
  alarm_description   = "An API task has failed its health check for 5 minutes."
  namespace           = "AWS/ApplicationELB"
  metric_name         = "UnHealthyHostCount"
  dimensions          = { LoadBalancer = aws_lb.api.arn_suffix, TargetGroup = aws_lb_target_group.api.arn_suffix }
  statistic           = "Maximum"
  period              = 60
  evaluation_periods  = 5
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

# Any SOS SMS that took longer than 10 s from the press to the provider.
resource "aws_cloudwatch_metric_alarm" "sos_delay" {
  for_each            = var.alarms_enabled ? toset(["sms", "push"]) : toset([])
  alarm_name          = "${var.name}-sos-${each.key}-delay"
  alarm_description   = "An SOS ${each.key} alert took over 10 s to send. Runbook: docs/runbooks/sos.md"
  namespace           = "TravelBuddy"
  metric_name         = "SOSAlertDelay"
  dimensions          = merge(local.app_dims, { Channel = each.key })
  statistic           = "Maximum"
  period              = 60
  evaluation_periods  = 1
  threshold           = 10
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
}

resource "aws_cloudwatch_metric_alarm" "sos_failed" {
  for_each            = var.alarms_enabled ? toset(["sms", "push"]) : toset([])
  alarm_name          = "${var.name}-sos-${each.key}-failed"
  alarm_description   = "An SOS ${each.key} alert gave up after its retries. Someone in danger may not have been reached. Runbook: docs/runbooks/sos.md"
  namespace           = "TravelBuddy"
  metric_name         = "SOSAlertFailed"
  dimensions          = merge(local.app_dims, { Channel = each.key })
  statistic           = "Sum"
  period              = 60
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
}

# The nightly reconciliation found money that doesn't match Razorpay.
resource "aws_cloudwatch_metric_alarm" "reconciliation" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-reconciliation-mismatch"
  alarm_description   = "The ledger and Razorpay disagree. Runbook: docs/runbooks/payments.md"
  namespace           = "TravelBuddy"
  metric_name         = "ReconciliationMismatches"
  dimensions          = local.app_dims
  statistic           = "Sum"
  period              = 3600
  evaluation_periods  = 1
  threshold           = 0
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
}

# Background work (outbox, payment steps) failing repeatedly.
resource "aws_cloudwatch_metric_alarm" "outbox_failures" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-outbox-failures"
  alarm_description   = "Notifications or events are failing to publish (over 20 in 15 minutes)."
  namespace           = "TravelBuddy"
  metric_name         = "OutboxFailures"
  dimensions          = local.app_dims
  statistic           = "Sum"
  period              = 900
  evaluation_periods  = 1
  threshold           = 20
  comparison_operator = "GreaterThanThreshold"
  treat_missing_data  = "notBreaching"
  alarm_actions       = local.alarm_actions
}

resource "aws_cloudwatch_metric_alarm" "db_cpu" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-db-cpu"
  alarm_description   = "Database CPU over 80% for 15 minutes."
  namespace           = "AWS/RDS"
  metric_name         = "CPUUtilization"
  dimensions          = { DBInstanceIdentifier = aws_db_instance.main.identifier }
  statistic           = "Average"
  period              = 300
  evaluation_periods  = 3
  threshold           = 80
  comparison_operator = "GreaterThanThreshold"
  alarm_actions       = local.alarm_actions
  ok_actions          = local.alarm_actions
}

resource "aws_cloudwatch_metric_alarm" "db_storage" {
  count               = var.alarms_enabled ? 1 : 0
  alarm_name          = "${var.name}-db-storage"
  alarm_description   = "Under 5 GB of database storage left (autoscaling may be at its maximum)."
  namespace           = "AWS/RDS"
  metric_name         = "FreeStorageSpace"
  dimensions          = { DBInstanceIdentifier = aws_db_instance.main.identifier }
  statistic           = "Minimum"
  period              = 300
  evaluation_periods  = 1
  threshold           = 5 * 1024 * 1024 * 1024
  comparison_operator = "LessThanThreshold"
  alarm_actions       = local.alarm_actions
}

# One dashboard with the launch targets side by side.
resource "aws_cloudwatch_dashboard" "api" {
  dashboard_name = "${var.name}-api"
  dashboard_body = jsonencode({
    widgets = [
      {
        type = "metric", x = 0, y = 0, width = 12, height = 6
        properties = {
          title  = "Requests and 5xx (ALB)"
          region = "ap-south-1"
          stat   = "Sum"
          period = 60
          metrics = [
            ["AWS/ApplicationELB", "RequestCount", "LoadBalancer", aws_lb.api.arn_suffix],
            [".", "HTTPCode_Target_5XX_Count", ".", "."],
          ]
        }
      },
      {
        type = "metric", x = 12, y = 0, width = 12, height = 6
        properties = {
          title       = "Latency p50 / p95 / p99 (target: p95 < 300 ms)"
          region      = "ap-south-1"
          period      = 60
          annotations = { horizontal = [{ value = 0.3, label = "p95 target" }] }
          metrics = [
            ["AWS/ApplicationELB", "TargetResponseTime", "LoadBalancer", aws_lb.api.arn_suffix, { stat = "p50" }],
            ["...", { stat = "p95" }],
            ["...", { stat = "p99" }],
          ]
        }
      },
      {
        type = "metric", x = 0, y = 6, width = 12, height = 6
        properties = {
          title  = "SOS alert delay, max seconds (target: < 10 s)"
          region = "ap-south-1"
          stat   = "Maximum"
          period = 60
          metrics = [
            ["TravelBuddy", "SOSAlertDelay", "Service", "api", "Environment", var.environment, "Channel", "sms"],
            ["...", "push"],
          ]
        }
      },
      {
        type = "metric", x = 12, y = 6, width = 12, height = 6
        properties = {
          title  = "Business: SOS opened, assistant replies, reconciliation mismatches"
          region = "ap-south-1"
          stat   = "Sum"
          period = 300
          metrics = [
            ["TravelBuddy", "SOSOpened", "Service", "api", "Environment", var.environment],
            [".", "ReconciliationMismatches", ".", ".", ".", "."],
            [".", "OutboxFailures", ".", ".", ".", "."],
            [".", "AssistantReplies", ".", ".", ".", ".", "Status", "complete"],
          ]
        }
      },
      {
        type = "metric", x = 0, y = 12, width = 12, height = 6
        properties = {
          title  = "ECS CPU and memory %"
          region = "ap-south-1"
          stat   = "Average"
          period = 60
          metrics = [
            ["AWS/ECS", "CPUUtilization", "ClusterName", aws_ecs_cluster.main.name, "ServiceName", aws_ecs_service.api.name],
            [".", "MemoryUtilization", ".", ".", ".", "."],
          ]
        }
      },
      {
        type = "metric", x = 12, y = 12, width = 12, height = 6
        properties = {
          title  = "Database CPU % and connections"
          region = "ap-south-1"
          stat   = "Average"
          period = 60
          metrics = [
            ["AWS/RDS", "CPUUtilization", "DBInstanceIdentifier", aws_db_instance.main.identifier],
            [".", "DatabaseConnections", ".", ".", { yAxis = "right" }],
          ]
        }
      },
    ]
  })
}
