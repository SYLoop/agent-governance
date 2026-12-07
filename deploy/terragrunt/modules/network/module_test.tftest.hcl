mock_provider "aws" {
  mock_resource "aws_cloudwatch_log_group" {
    defaults = {
      arn = "arn:aws:logs:us-east-1:aws:log-group:flow"
    }
  }

  mock_resource "aws_iam_role" {
    defaults = {
      arn = "arn:aws:iam::aws:role/flow"
      id  = "flow"
    }
  }

  mock_resource "aws_vpc" {
    defaults = {
      id = "vpc-mock"
    }
  }

  mock_resource "aws_subnet" {
    defaults = {
      id = "subnet-mock"
    }
  }

  mock_resource "aws_security_group" {
    defaults = {
      id = "sg-mock"
    }
  }
}

run "private_without_nat" {
  command = plan

  variables {
    name_prefix        = "ag-test"
    region             = "us-east-1"
    cidr_block         = "10.20.0.0/16"
    azs                = ["us-east-1a", "us-east-1b"]
    kms_key_arn        = "arn:aws:kms:us-east-1:aws:key/mock"
    log_retention_days = 30
  }

  assert {
    condition     = aws_vpc.this.enable_dns_support && aws_vpc.this.enable_dns_hostnames
    error_message = "DNS support and hostnames must stay on so interface endpoints can use private DNS."
  }

  assert {
    condition     = aws_subnet.public["us-east-1a"].map_public_ip_on_launch == false && aws_subnet.private["us-east-1a"].map_public_ip_on_launch == false
    error_message = "Subnets must not assign public addresses."
  }

  assert {
    condition     = length(aws_nat_gateway.this) == 0 && length(aws_route.private_nat) == 0
    error_message = "Private subnets must not have a NAT or a default route while NAT is disabled."
  }

  assert {
    condition     = length(aws_vpc_endpoint.interface) == 6 && aws_vpc_endpoint.s3.vpc_endpoint_type == "Gateway"
    error_message = "Private subnets need the interface endpoints and the S3 gateway endpoint."
  }

  assert {
    condition     = aws_flow_log.this.traffic_type == "ALL" && aws_cloudwatch_log_group.flow.retention_in_days == 30 && aws_cloudwatch_log_group.flow.kms_key_id == var.kms_key_arn
    error_message = "Flow logs must record all traffic and be encrypted."
  }

  assert {
    condition     = aws_vpc_security_group_ingress_rule.endpoints.cidr_ipv4 == "10.20.0.0/16"
    error_message = "Endpoint ingress must be the VPC CIDR, not the internet."
  }
}

run "nat_is_optional" {
  command = plan

  variables {
    name_prefix        = "ag-test"
    region             = "us-east-1"
    cidr_block         = "10.20.0.0/16"
    azs                = ["us-east-1a", "us-east-1b"]
    kms_key_arn        = "arn:aws:kms:us-east-1:aws:key/mock"
    log_retention_days = 30
    enable_nat_gateway = true
    single_nat_gateway = true
  }

  assert {
    condition     = length(aws_nat_gateway.this) == 1 && length(aws_route.private_nat) == 2
    error_message = "A single NAT must serve every private subnet when it is enabled."
  }
}
