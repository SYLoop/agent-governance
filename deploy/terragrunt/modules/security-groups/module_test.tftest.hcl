mock_provider "aws" {}

run "closed" {
  command = plan

  variables {
    name_prefix                = "ag-test"
    vpc_id                     = "vpc-mock"
    vpc_cidr                   = "10.20.0.0/16"
    endpoint_security_group_id = "sg-mock-endpoints"
    alb_ingress_cidrs          = []
  }

  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.alb_https) == 0
    error_message = "The load balancer must have no ingress until a CIDR is set."
  }

  assert {
    condition     = aws_vpc_security_group_ingress_rule.postgres.referenced_security_group_id == aws_security_group.control_plane.id
    error_message = "PostgreSQL must accept traffic only from the control plane."
  }

  assert {
    condition     = aws_vpc_security_group_ingress_rule.redis.from_port == 6379 && aws_vpc_security_group_egress_rule.control_plane_endpoints.from_port == 443
    error_message = "Redis and VPC endpoint rules must stay on their ports."
  }

  assert {
    condition     = aws_vpc_security_group_egress_rule.control_plane_dns_udp.cidr_ipv4 == "10.20.0.0/16"
    error_message = "DNS egress must be the VPC CIDR."
  }
}

run "rejects_world_cidr" {
  command = plan

  variables {
    name_prefix                = "ag-test"
    vpc_id                     = "vpc-mock"
    vpc_cidr                   = "10.20.0.0/16"
    endpoint_security_group_id = "sg-mock-endpoints"
    alb_ingress_cidrs          = ["0.0.0.0/0"]
  }

  expect_failures = [var.alb_ingress_cidrs]
}

run "allows_a_narrow_cidr" {
  command = plan

  variables {
    name_prefix                = "ag-test"
    vpc_id                     = "vpc-mock"
    vpc_cidr                   = "10.20.0.0/16"
    endpoint_security_group_id = "sg-mock-endpoints"
    alb_ingress_cidrs          = ["203.0.113.10/32"]
  }

  assert {
    condition     = aws_vpc_security_group_ingress_rule.alb_https["203.0.113.10/32"].cidr_ipv4 == "203.0.113.10/32"
    error_message = "A specific client CIDR must be accepted on 443."
  }
}
