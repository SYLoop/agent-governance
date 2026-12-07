# Composes the AWS dependencies into the Helm values WP1b will install.
# Passwords are not accepted and are not emitted. The chart reads them from
# the Kubernetes secret named in postgres.existingSecret, which WP1b creates
# from the secret ARNs. api.replicas and gateway.replicas stay at 1 because
# a second pod would mint a different CA.

locals {
  helm_values = {
    image = {
      registry = var.image_registry
      tag      = var.image_tag
    }
    postgres = {
      external = {
        enabled = true
        host    = var.postgres.host
        port    = var.postgres.port
        sslmode = "require"
      }
      user           = var.postgres.username
      database       = var.postgres.database
      appUser        = var.postgres.app_username
      existingSecret = var.postgres.existing_secret_name
    }
    redis = {
      external = {
        enabled = true
        host    = var.redis.host
        port    = var.redis.port
      }
    }
    nats = {
      enabled = true
    }
    api = {
      replicas = 1
    }
    gateway = {
      replicas = 1
      dnsNames = var.gateway_dns_names
    }
    console = {
      replicas        = 1
      bootstrapTenant = "local"
    }
    workers = {
      policy = {
        enabled = false
      }
      audit = {
        enabled = false
      }
    }
    irsa = {
      implemented = var.iam_implemented
      roleArns    = var.irsa_role_arns
    }
    messaging = var.messaging
    cluster = {
      name = var.cluster_name
    }
  }
}
