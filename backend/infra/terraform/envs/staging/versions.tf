terraform {
  required_version = ">= 1.10"
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }

  # Native S3 state locking (Terraform >= 1.10): no DynamoDB table needed.
  # The bucket name is passed at init time so it is not hard-coded:
  #   terraform init -backend-config="bucket=travelbuddy-tfstate-<account-id>"
  backend "s3" {
    key          = "staging/terraform.tfstate"
    region       = "ap-south-1"
    encrypt      = true
    use_lockfile = true
  }
}

provider "aws" {
  region = "ap-south-1"
  default_tags {
    tags = {
      project     = "travelbuddy"
      environment = "staging"
      managed-by  = "terraform"
    }
  }
}
