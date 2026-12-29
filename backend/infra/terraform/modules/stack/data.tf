# PostgreSQL 18 (RDS) and Valkey (ElastiCache).
#
# Backups: automated snapshots plus point-in-time recovery (restorable to
# any second in the retention window, so RPO is ~5 minutes, inside the
# 15-minute target). The restore drill (docs/runbooks/restore-drill.md)
# proves it every quarter.

resource "aws_db_parameter_group" "pg" {
  name   = "${var.name}-pg18"
  family = "postgres18"

  parameter {
    name  = "rds.force_ssl"
    value = "1"
  }
  parameter {
    name  = "log_min_duration_statement"
    value = "500" # log queries slower than 500 ms
  }
}

resource "aws_db_instance" "main" {
  identifier     = var.name
  engine         = "postgres"
  engine_version = "18"
  instance_class = var.db_instance_class

  db_name  = "travelbuddy"
  username = "travelbuddy"
  # RDS creates the password in Secrets Manager and rotates it.
  manage_master_user_password = true

  allocated_storage     = var.db_allocated_storage
  max_allocated_storage = var.db_max_allocated_storage
  storage_type          = "gp3"
  storage_encrypted     = true

  db_subnet_group_name   = module.vpc.database_subnet_group_name
  vpc_security_group_ids = [aws_security_group.db.id]
  parameter_group_name   = aws_db_parameter_group.pg.name
  publicly_accessible    = false
  multi_az               = var.db_multi_az

  backup_retention_period         = var.db_backup_retention_days
  backup_window                   = "20:00-21:00" # 01:30-02:30 IST
  maintenance_window              = "sun:21:30-sun:22:30"
  auto_minor_version_upgrade      = true
  performance_insights_enabled    = true
  monitoring_interval             = var.db_enhanced_monitoring ? 60 : 0
  monitoring_role_arn             = var.db_enhanced_monitoring ? aws_iam_role.rds_monitoring[0].arn : null
  enabled_cloudwatch_logs_exports = ["postgresql"]
  deletion_protection             = true
  skip_final_snapshot             = false
  final_snapshot_identifier       = "${var.name}-final"
  copy_tags_to_snapshot           = true
}

resource "aws_elasticache_subnet_group" "cache" {
  name       = "${var.name}-cache"
  subnet_ids = module.vpc.database_subnets
}

resource "aws_elasticache_replication_group" "cache" {
  replication_group_id = "${var.name}-valkey"
  description          = "TravelBuddy ${var.environment}: rate limits, presence, pub/sub"
  engine               = "valkey"
  engine_version       = "8.0"
  node_type            = var.cache_node_type
  num_cache_clusters   = var.cache_nodes
  port                 = 6379

  subnet_group_name          = aws_elasticache_subnet_group.cache.name
  security_group_ids         = [aws_security_group.cache.id]
  at_rest_encryption_enabled = true
  transit_encryption_enabled = true
  automatic_failover_enabled = var.cache_nodes > 1 # needs 2+ nodes
  multi_az_enabled           = var.cache_nodes > 1
  snapshot_retention_limit   = var.cache_nodes > 1 ? 7 : 1
}

# Enhanced Monitoring: per-process OS metrics (production).
data "aws_iam_policy_document" "rds_monitoring_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["monitoring.rds.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "rds_monitoring" {
  count              = var.db_enhanced_monitoring ? 1 : 0
  name               = "${var.name}-rds-monitoring"
  assume_role_policy = data.aws_iam_policy_document.rds_monitoring_assume.json
}

resource "aws_iam_role_policy_attachment" "rds_monitoring" {
  count      = var.db_enhanced_monitoring ? 1 : 0
  role       = aws_iam_role.rds_monitoring[0].name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonRDSEnhancedMonitoringRole"
}
