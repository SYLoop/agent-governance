mock_provider "aws" {}

run "rotation" {
  command = plan

  variables {
    name_prefix = "ag-test"
  }

  assert {
    condition     = aws_kms_key.this.enable_key_rotation == true
    error_message = "The data key must rotate."
  }

  assert {
    condition     = aws_kms_key.this.deletion_window_in_days == 30
    error_message = "The data key must wait 30 days before deletion."
  }

  assert {
    condition     = aws_kms_alias.this.name == "alias/ag-test-data"
    error_message = "The alias must be derived from name_prefix."
  }
}
