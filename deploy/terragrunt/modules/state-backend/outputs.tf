output "bucket_name" {
  description = "State bucket name. root.hcl reads the same value from TG_STATE_BUCKET."
  value       = aws_s3_bucket.state.bucket
}

output "log_bucket_name" {
  description = "Bucket that receives access logs for the state bucket."
  value       = aws_s3_bucket.logs.bucket
}

output "lock_table_name" {
  description = "DynamoDB lock table. root.hcl reads the same value from TG_STATE_LOCK_TABLE."
  value       = aws_dynamodb_table.lock.name
}

output "kms_key_arn" {
  description = "Key that encrypts the state bucket and the lock table."
  value       = aws_kms_key.this.arn
}
