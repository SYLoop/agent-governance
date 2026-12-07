# WP1b fills oidc_provider_arn. Until then there is no cluster identity to trust,
# so this module creates no roles rather than a placeholder principal.

locals {
  accounts = var.oidc_provider_arn == "" ? toset([]) : toset(var.service_accounts)
}

resource "terraform_data" "irsa_inputs" {
  input = var.oidc_provider_arn

  lifecycle {
    precondition {
      condition     = var.oidc_provider_arn == "" || (var.oidc_provider_url != "" && var.kms_key_arn != "" && length(var.secret_arns) > 0)
      error_message = "IRSA roles need the OIDC URL, the KMS key ARN, and at least one secret ARN."
    }
  }
}

locals {
  assume_policies = {
    for name in local.accounts : name => jsonencode({
      Version = "2012-10-17"
      Statement = [{
        Sid    = "IRSAAssume"
        Effect = "Allow"
        Action = "sts:AssumeRoleWithWebIdentity"
        Principal = {
          Federated = var.oidc_provider_arn
        }
        Condition = {
          StringEquals = {
            "${var.oidc_provider_url}:aud" = "sts.amazonaws.com"
            "${var.oidc_provider_url}:sub" = "system:serviceaccount:${var.namespace}:${name}"
          }
        }
      }]
    })
  }
  read_policies = {
    for name in local.accounts : name => jsonencode({
      Version = "2012-10-17"
      Statement = [
        {
          Sid    = "ReadProductSecrets"
          Effect = "Allow"
          Action = [
            "secretsmanager:GetSecretValue",
            "secretsmanager:DescribeSecret",
          ]
          Resource = var.secret_arns
        },
        {
          Sid    = "DecryptProductKey"
          Effect = "Allow"
          Action = [
            "kms:Decrypt",
            "kms:DescribeKey",
          ]
          Resource = var.kms_key_arn
        },
      ]
    })
  }
}

resource "aws_iam_role" "service" {
  for_each = local.accounts

  name               = "${var.name_prefix}-${each.key}"
  assume_role_policy = local.assume_policies[each.key]
  tags               = merge(var.tags, { Name = "${var.name_prefix}-${each.key}" })
}

resource "aws_iam_role_policy" "service" {
  for_each = local.accounts

  name   = "${var.name_prefix}-${each.key}"
  role   = aws_iam_role.service[each.key].id
  policy = local.read_policies[each.key]
}
