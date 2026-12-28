mock_provider "aws" {}

run "stub" {
  command = plan

  variables {
    name_prefix        = "ag-test"
    cluster_name       = "ag-test"
    vpc_id             = "vpc-mock"
    private_subnet_ids = ["subnet-mock-a", "subnet-mock-b"]
    public_subnet_ids  = ["subnet-mock-c", "subnet-mock-d"]
  }

  assert {
    condition     = output.implemented == false && output.oidc_provider_arn == "" && output.cluster_endpoint == "" && output.endpoint_public_access == false
    error_message = "Disabled, the module must not claim the cluster, the OIDC provider, or a public API exists."
  }

  assert {
    condition     = output.cluster_name == "ag-test" && output.kubernetes_version == "1.32" && output.requested_node_group.instance_types[0] == "t3.medium"
    error_message = "The stub must still publish the cluster name, version, and node shape WP1b will use."
  }
}

run "rejects_open_public_endpoint" {
  command = plan

  variables {
    name_prefix                  = "ag-test"
    cluster_name                 = "ag-test"
    vpc_id                       = "vpc-mock"
    private_subnet_ids           = ["subnet-mock-a", "subnet-mock-b"]
    public_subnet_ids            = ["subnet-mock-c", "subnet-mock-d"]
    endpoint_public_access       = true
    endpoint_public_access_cidrs = ["0.0.0.0/0"]
  }

  expect_failures = [var.endpoint_public_access_cidrs]
}
