# One-time setup: the S3 bucket that stores Terraform state for every
# environment. Run once per AWS account with local state:
#
#   cd backend/infra/terraform/bootstrap
#   terraform init && terraform apply -var state_bucket=travelbuddy-tfstate-<account-id>

terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }
}

variable "state_bucket" {
  description = "Globally unique bucket name, e.g. travelbuddy-tfstate-123456789012"
  type        = string
}

provider "aws" {
  region = "ap-south-1"
  default_tags {
    tags = { project = "travelbuddy", managed-by = "terraform", component = "tfstate" }
  }
}

resource "aws_s3_bucket" "state" {
  bucket = var.state_bucket
  lifecycle { prevent_destroy = true }
}

resource "aws_s3_bucket_versioning" "state" {
  bucket = aws_s3_bucket.state.id
  versioning_configuration { status = "Enabled" }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    apply_server_side_encryption_by_default { sse_algorithm = "aws:kms" }
  }
}

resource "aws_s3_bucket_public_access_block" "state" {
  bucket                  = aws_s3_bucket.state.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

output "state_bucket" { value = aws_s3_bucket.state.bucket }
