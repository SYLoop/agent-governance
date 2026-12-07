run "not_ready" {
  command = plan

  variables {
    name_prefix       = "ag-test"
    image_registry    = "ecr-placeholder.dkr.ecr.us-east-1.amazonaws.com/agent-governance"
    image_tag         = "test"
    gateway_dns_names = "localhost,gateway"
    cluster_name      = "ag-test"
    eks_implemented   = false
    iam_implemented   = false
    postgres = {
      host                 = "db.mock.internal"
      port                 = 5432
      database             = "governance"
      username             = "governance"
      app_username         = "governance_app"
      master_secret_arn    = "arn:aws:secretsmanager:us-east-1:aws:secret:master"
      app_secret_arn       = "arn:aws:secretsmanager:us-east-1:aws:secret:app"
      existing_secret_name = "ag-test-db"
    }
    redis = {
      host       = "redis.mock.internal"
      port       = 6379
      secret_arn = "arn:aws:secretsmanager:us-east-1:aws:secret:redis"
    }
    messaging = {
      implemented        = true
      audit_topic_arn    = "arn:aws:sns:us-east-1:aws:ag-test-audit.fifo"
      alert_topic_arn    = "arn:aws:sns:us-east-1:aws:ag-test-alert.fifo"
      audit_queue_url    = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-audit.fifo"
      audit_dlq_arn      = "arn:aws:sqs:us-east-1:aws:ag-test-audit-dlq.fifo"
      alert_queue_url    = "https://sqs.us-east-1.amazonaws.com/aws/ag-test-alert.fifo"
      alert_dlq_arn      = "arn:aws:sqs:us-east-1:aws:ag-test-alert-dlq.fifo"
      publish_policy_arn = "arn:aws:iam::aws:policy/ag-test-messaging-publish"
      consume_policy_arn = "arn:aws:iam::aws:policy/ag-test-messaging-consume"
      nats_subjects = {
        kill     = "agent-governance.kill"
        approval = "agent-governance.approval"
        audit    = "agent-governance.audit"
        alert    = "agent-governance.alert"
      }
    }
  }

  assert {
    condition     = output.install_ready == false && output.helm_values.api.replicas == 1 && output.helm_values.gateway.replicas == 1
    error_message = "The install must stay blocked, and the API and gateway must stay at one replica."
  }

  assert {
    condition     = output.helm_values.postgres.external.enabled == true && output.helm_values.postgres.external.host == "db.mock.internal" && output.helm_values.postgres.external.sslmode == "require"
    error_message = "Helm values must point Postgres at RDS with TLS."
  }

  assert {
    condition     = output.helm_values.redis.external.host == "redis.mock.internal" && output.helm_values.nats.enabled == true
    error_message = "Helm values must point Redis at ElastiCache and leave NATS enabled for WP1c."
  }

  assert {
    condition     = !contains(keys(output.helm_values.postgres), "password") && !contains(keys(output.helm_values.redis), "password") && !contains(keys(output.helm_values.console), "bootstrapPassword")
    error_message = "Helm values must not carry passwords."
  }

  assert {
    condition     = output.helm_values.messaging.nats_subjects.kill == "agent-governance.kill" && output.secret_arns.postgres_app == "arn:aws:secretsmanager:us-east-1:aws:secret:app"
    error_message = "The messaging subjects and secret ARNs must pass through for WP1b and WP1c."
  }
}

run "rejects_a_dsn" {
  command = plan

  variables {
    name_prefix       = "ag-test"
    image_registry    = "ecr-placeholder.dkr.ecr.us-east-1.amazonaws.com/agent-governance"
    image_tag         = "test"
    gateway_dns_names = "localhost,gateway"
    cluster_name      = "ag-test"
    eks_implemented   = false
    iam_implemented   = false
    postgres = {
      host                 = "postgres://db.mock.internal/governance"
      port                 = 5432
      database             = "governance"
      username             = "governance"
      app_username         = "governance_app"
      master_secret_arn    = ""
      app_secret_arn       = ""
      existing_secret_name = "ag-test-db"
    }
    redis = {
      host       = "redis.mock.internal"
      port       = 6379
      secret_arn = "arn:aws:secretsmanager:us-east-1:aws:secret:redis"
    }
    messaging = {
      implemented        = false
      audit_topic_arn    = ""
      alert_topic_arn    = ""
      audit_queue_url    = ""
      audit_dlq_arn      = ""
      alert_queue_url    = ""
      alert_dlq_arn      = ""
      publish_policy_arn = ""
      consume_policy_arn = ""
      nats_subjects = {
        kill     = "agent-governance.kill"
        approval = "agent-governance.approval"
        audit    = "agent-governance.audit"
        alert    = "agent-governance.alert"
      }
    }
  }

  expect_failures = [var.postgres]
}
