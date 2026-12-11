data "aws_caller_identity" "current" {}
data "aws_region" "current" {}
data "aws_partition" "current" {}

# jsonencode, not the IAM policy document data source. The offline test
# mocks data sources, and a mocked policy document is not JSON.
# The account root statement lets IAM policies in this account grant
# kms:Decrypt and kms:GenerateDataKey. It is not a public principal.
# SNS delivers to an encrypted queue with its own credentials. SourceAccount
# keeps that grant inside the account that owns the key. The account id
# comes from the caller identity at apply time and is not written here.
# CloudWatch Logs encrypts the VPC flow-log, RDS and EKS log groups with this
# key; the encryption-context condition limits it to log groups in this
# account and region (found on the first live apply, 2026-12-11).
locals {
  key_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid       = "EnableIAM"
        Effect    = "Allow"
        Principal = { AWS = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:root" }
        Action    = "kms:*"
        Resource  = "*"
      },
      {
        Sid    = "AllowMessagingServices"
        Effect = "Allow"
        Principal = {
          Service = [
            "sns.amazonaws.com",
            "sqs.amazonaws.com",
          ]
        }
        Action = [
          "kms:Decrypt",
          "kms:GenerateDataKey",
          "kms:GenerateDataKeyWithoutPlaintext",
        ]
        Resource = "*"
        Condition = {
          StringEquals = {
            "aws:SourceAccount" = data.aws_caller_identity.current.account_id
          }
        }
      },
      {
        Sid       = "AllowCloudWatchLogs"
        Effect    = "Allow"
        Principal = { Service = "logs.${data.aws_region.current.region}.amazonaws.com" }
        Action = [
          "kms:Encrypt*",
          "kms:Decrypt*",
          "kms:ReEncrypt*",
          "kms:GenerateDataKey*",
          "kms:Describe*",
        ]
        Resource = "*"
        Condition = {
          ArnLike = {
            "kms:EncryptionContext:aws:logs:arn" = "arn:${data.aws_partition.current.partition}:logs:${data.aws_region.current.region}:${data.aws_caller_identity.current.account_id}:log-group:*"
          }
        }
      },
    ]
  })
}

resource "aws_kms_key" "this" {
  description             = var.description != "" ? var.description : "Encrypts ${var.name_prefix} control-plane data."
  deletion_window_in_days = var.ephemeral ? 7 : 30
  enable_key_rotation     = true
  policy                  = local.key_policy
  tags                    = merge(var.tags, { Name = "${var.name_prefix}-data" })
}

resource "aws_kms_alias" "this" {
  name          = "alias/${var.name_prefix}-data"
  target_key_id = aws_kms_key.this.key_id
}
