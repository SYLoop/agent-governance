data "aws_caller_identity" "current" {}

# jsonencode, not the IAM policy document data source. The offline test
# mocks data sources, and a mocked policy document is not JSON.
# The account root statement lets IAM policies in this account grant
# kms:Decrypt and kms:GenerateDataKey. It is not a public principal.
# SNS delivers to an encrypted queue with its own credentials. SourceAccount
# keeps that grant inside the account that owns the key. The account id
# comes from the caller identity at apply time and is not written here.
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
