output "vpc_id" {
  description = "VPC id. Security groups and the EKS stub consume this."
  value       = aws_vpc.this.id
}

output "vpc_cidr" {
  description = "VPC CIDR. DNS egress rules use it."
  value       = aws_vpc.this.cidr_block
}

output "public_subnet_ids" {
  description = "Public subnet ids in azs order. WP1b places a load balancer here. Instances do not get public addresses."
  value       = [for az in var.azs : aws_subnet.public[az].id]
}

output "private_subnet_ids" {
  description = "Private subnet ids in azs order. RDS, Redis, and the future node group use these."
  value       = [for az in var.azs : aws_subnet.private[az].id]
}

output "endpoint_security_group_id" {
  description = "Security group on the interface VPC endpoints."
  value       = aws_security_group.endpoints.id
}

output "nat_gateway_ids" {
  description = "NAT gateway ids. Empty while enable_nat_gateway is false."
  value       = [for nat in aws_nat_gateway.this : nat.id]
}
