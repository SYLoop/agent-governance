output "postgres_security_group_id" {
  description = "Security group for RDS. Only the control plane may connect."
  value       = aws_security_group.postgres.id
}

output "redis_security_group_id" {
  description = "Security group for ElastiCache. Only the control plane may connect."
  value       = aws_security_group.redis.id
}

output "control_plane_security_group_id" {
  description = "Security group WP1b attaches to the control-plane pods."
  value       = aws_security_group.control_plane.id
}

output "alb_security_group_id" {
  description = "Security group WP1b attaches to the load balancer."
  value       = aws_security_group.alb.id
}
